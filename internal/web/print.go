package web

import (
	"net/http"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/shopspring/decimal"
)

func (s *Server) printInvoice(w http.ResponseWriter, r *http.Request, roles []string) {
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	if !security.Can(roles, "INVOICE_VIEW") {
		s.fail(w, 403)
		return
	}
	rows, e := list(r.Context(), s.db, `SELECT i.invoice_number,c.name,i.invoice_date,i.due_date,i.amount::text,i.tax_amount::text,(i.amount+i.tax_amount)::text total,
(SELECT company_name FROM company_config LIMIT 1) company,
(SELECT json_agg(json_build_object('description',l.description,'quantity',l.quantity::text,'amount',l.amount::text) ORDER BY l.id) FROM invoice_lines l WHERE l.id_invoice=i.id) lines FROM invoices i JOIN clients c ON c.id=i.id_client WHERE i.id::text=$1`, r.URL.Query().Get("id"))
	if e != nil {
		s.fail(w, 500)
		return
	}
	if len(rows) != 1 {
		s.fail(w, 404)
		return
	}
	raw, _ := rows[0]["total"].(string)
	total, err := decimal.NewFromString(raw)
	if err != nil {
		s.fail(w, 500)
		return
	}
	rows[0]["words"] = amountToWords(&total)
	_ = view.ExecuteTemplate(w, "invoicePrint", rows[0])
}
