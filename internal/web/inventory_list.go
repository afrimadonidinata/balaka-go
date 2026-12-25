package web

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"
)

// Keep the four decimal places used by inventory quantities and unit costs.
func inventoryNumber(v decimal.Decimal, places int32) string {
	whole, fraction, _ := strings.Cut(v.Abs().StringFixed(places), ".")
	formatted := rupiah(dec(whole)) + "," + fraction
	if v.IsNegative() {
		return "-" + formatted
	}
	return formatted
}

func (s *Server) inventoryList(w http.ResponseWriter, r *http.Request, forms, rows []obj) {
	q := r.URL.Query()
	search, filter := strings.TrimSpace(q.Get("search")), q.Get("filter")
	term := strings.ToLower(search)
	total := decimal.Zero
	products, services, empty := 0, 0, 0
	visible := rows[:0]
	for _, row := range rows {
		if term != "" && !strings.Contains(strings.ToLower(row["code"].(string)+" "+row["name"].(string)), term) {
			continue
		}
		qty := dec(row["qty"].(string))
		tracked := row["tracked"].(bool)
		status := "available"
		switch {
		case !tracked:
			status = "service"
		case !qty.IsPositive():
			status = "empty"
		case row["low"] == true:
			status = "low"
		}
		if filter != "" && filter != status && !(tracked && (filter == "product" || filter == row["method"])) {
			continue
		}
		row["status"] = status
		if tracked {
			products++
			if status == "empty" {
				empty++
			}
			cost := dec(row["cost"].(string))
			total = total.Add(cost)
			row["qty"] = inventoryNumber(qty, 4)
			row["cost"] = "Rp " + inventoryNumber(cost, 2)
			row["average"] = "Rp " + inventoryNumber(dec(row["average"].(string)), 4)
		} else {
			services++
		}
		visible = append(visible, row)
	}
	s.accountPage(w, r, "inventory", obj{
		"Base": "/inventory", "Rows": visible, "Forms": forms, "Search": search, "Filter": filter, "Saved": q.Has("saved"),
		"Products": products, "Services": services, "Empty": empty, "Total": "Rp " + inventoryNumber(total, 2),
		"Filters": []struct{ Value, Label string }{{"product", "Produk"}, {"service", "Jasa"}, {"available", "Stok tersedia"}, {"low", "Stok menipis"}, {"empty", "Stok habis"}, {"FIFO", "FIFO"}, {"WEIGHTED_AVERAGE", "Rata-rata tertimbang"}},
	}, 200)
}

func (s *Server) productionList(w http.ResponseWriter, r *http.Request, forms, rows []obj) {
	recipes, err := list(r.Context(), s.db, `SELECT b.code,p.name,p.unit,b.output_quantity::text AS qty,
 (SELECT json_agg(json_build_object('name',c.name,'code',c.code,'qty',l.quantity::text,'unit',c.unit) ORDER BY l.line_order)
 FROM bill_of_material_lines l JOIN products c ON c.id=l.id_component WHERE l.id_bill_of_material=b.id) AS ingredients
 FROM bill_of_materials b JOIN products p ON p.id=b.id_product WHERE b.active ORDER BY b.code`)
	if err != nil {
		s.fail(w, 500)
		return
	}
	for _, recipe := range recipes {
		recipe["qty"] = inventoryNumber(dec(recipe["qty"].(string)), 4)
		lines, _ := recipe["ingredients"].([]any)
		for _, line := range lines {
			item := line.(map[string]any)
			item["qty"] = inventoryNumber(dec(item["qty"].(string)), 4)
		}
	}
	states := map[string]string{"DRAFT": "Draf", "IN_PROGRESS": "Dalam proses", "COMPLETED": "Selesai", "CANCELLED": "Dibatalkan"}
	search, status := strings.TrimSpace(r.URL.Query().Get("search")), r.URL.Query().Get("status")
	term := strings.ToLower(search)
	visible := rows[:0]
	total := decimal.Zero
	completed := 0
	for _, row := range rows {
		state := row["status"].(string)
		text := row["number"].(string) + " " + row["recipe"].(string) + " " + row["code"].(string) + " " + row["name"].(string)
		if (status != "" && state != status) || !strings.Contains(strings.ToLower(text), term) {
			continue
		}
		cost := dec(row["cost"].(string))
		if state == "COMPLETED" {
			completed++
			total = total.Add(cost)
		}
		row["label"] = states[state]
		row["qty"] = inventoryNumber(dec(row["qty"].(string)), 4)
		row["cost"] = "Rp " + inventoryNumber(cost, 2)
		row["price"] = "Rp " + inventoryNumber(dec(row["price"].(string)), 4)
		visible = append(visible, row)
	}
	s.accountPage(w, r, "production-orders", obj{
		"Base": "/production-orders", "Forms": forms, "Rows": visible, "Saved": r.URL.Query().Has("saved"),
		"Search": search, "Status": status, "States": states, "Recipes": recipes, "Completed": completed, "Total": "Rp " + inventoryNumber(total, 2),
	}, 200)
}
