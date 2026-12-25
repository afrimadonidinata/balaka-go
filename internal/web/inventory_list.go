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
		"Rows": visible, "Forms": forms, "Search": search, "Filter": filter, "Saved": q.Has("saved"),
		"Products": products, "Services": services, "Empty": empty, "Total": "Rp " + inventoryNumber(total, 2),
		"Filters": []struct{ Value, Label string }{{"product", "Produk"}, {"service", "Jasa"}, {"available", "Stok tersedia"}, {"low", "Stok menipis"}, {"empty", "Stok habis"}, {"FIFO", "FIFO"}, {"WEIGHTED_AVERAGE", "Rata-rata tertimbang"}},
	}, 200)
}
