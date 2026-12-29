package web

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"
)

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
			row["qty"] = numbers(r.Context()).format(qty, 4, false)
			row["cost"] = numbers(r.Context()).money(cost)
			row["average"] = numbers(r.Context()).Symbol(numbers(r.Context()).format(dec(row["average"].(string)), 4, false))
		} else {
			services++
		}
		visible = append(visible, row)
	}
	s.accountPage(w, r, "inventory", obj{
		"Base": "/inventory", "Rows": visible, "Forms": forms, "Search": search, "Filter": filter, "Saved": q.Has("saved"),
		"Products": products, "Services": services, "Empty": empty, "Total": numbers(r.Context()).money(total),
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
		recipe["qty"] = numbers(r.Context()).format(dec(recipe["qty"].(string)), 4, false)
		lines, _ := recipe["ingredients"].([]any)
		for _, line := range lines {
			item := line.(map[string]any)
			item["qty"] = numbers(r.Context()).format(dec(item["qty"].(string)), 4, false)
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
		row["qty"] = numbers(r.Context()).format(dec(row["qty"].(string)), 4, false)
		row["cost"] = numbers(r.Context()).money(cost)
		row["price"] = numbers(r.Context()).Symbol(numbers(r.Context()).format(dec(row["price"].(string)), 4, false))
		visible = append(visible, row)
	}
	s.accountPage(w, r, "production-orders", obj{
		"Base": "/production-orders", "Forms": forms, "Rows": visible, "Saved": r.URL.Query().Has("saved"),
		"Search": search, "Status": status, "States": states, "Recipes": recipes, "Completed": completed, "Total": numbers(r.Context()).money(total),
	}, 200)
}
