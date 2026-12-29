package web

import (
	"net/http"
	"strings"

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
	key, value := "i.id::text", r.URL.Query().Get("id")
	if num := r.PathValue("invoiceNumber"); num != "" {
		key, value = "i.invoice_number", num
	}
	rows, e := list(r.Context(), s.db, `SELECT i.invoice_number,c.name,i.invoice_date,i.due_date,i.notes,i.status,i.amount::text,i.tax_amount::text,(i.amount+i.tax_amount)::text total,
 p.code||' - '||p.name project,config.company_name company,config.tax_id,config.signing_officer_name,config.company_logo_path IS NOT NULL logo,
 (SELECT json_agg(json_build_object('description',l.description,'quantity',l.quantity::text,'unit',l.unit_price::text,'rate',coalesce(l.tax_rate,0.00)::text,'amount',l.amount::text) ORDER BY l.line_order,l.id) FROM invoice_lines l WHERE l.id_invoice=i.id) lines
 FROM invoices i JOIN clients c ON c.id=i.id_client LEFT JOIN projects p ON p.id=i.id_project CROSS JOIN company_config config WHERE `+key+"=$1", value)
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
	d := rows[0]
	d["Numbers"] = numbers(r.Context())
	d["badge"] = invoiceStatuses[d["status"].(string)]
	for _, key := range []string{"amount", "tax_amount", "total"} {
		d[key] = numbers(r.Context()).money(dec(d[key].(string)))
	}
	lines, _ := d["lines"].([]any)
	for i, v := range lines {
		l := v.(map[string]any)
		l["position"] = i + 1
		for _, key := range []string{"unit", "amount"} {
			l[key] = numbers(r.Context()).money(dec(l[key].(string)))
		}
	}
	d["words"] = amountToWords(&total)
	const policy = "Content-Security-Policy"
	w.Header().Set(policy, strings.Replace(w.Header().Get(policy), "img-src data:", "img-src 'self'", 1))
	_ = view.ExecuteTemplate(w, "invoicePrint", rows[0])
}
