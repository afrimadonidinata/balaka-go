package web

import (
	"context"
	_ "embed"
	"net/http"
	"strconv"
)

//go:embed invoice_picker.js
var invoicePicker string

var invoiceStatuses = map[string]string{"DRAFT": "Draf", "SENT": "Terkirim", "PAID": "Lunas", "OVERDUE": "Jatuh Tempo", "PARTIAL": "Sebagian", "CANCELLED": "Dibatalkan"}

func (s *Server) invoiceList(w http.ResponseWriter, r *http.Request, data obj) {
	sid := cookie(r, "sid")
	s.mu.Lock()
	if u, ok := s.sessions[sid]; ok && u.invoiceNum == "" && u.invoiceMessage != "" {
		data["Message"] = u.invoiceMessage
		u.invoiceMessage = ""
		s.sessions[sid] = u
	}
	s.mu.Unlock()
	q := r.URL.Query()
	status, client, project := q.Get("status"), q.Get("clientId"), q.Get("projectId")
	page := 0
	if q.Get("page") != "" {
		n, err := strconv.Atoi(q.Get("page"))
		if err != nil || n < 0 || n > 100000000 {
			s.fail(w, 400)
			return
		}
		page = n
	}
	if status != "" && invoiceStatuses[status] == "" {
		s.fail(w, 400)
		return
	}
	ctx := r.Context()
	clients, err := list(ctx, s.db, "SELECT id,code||' - '||name label FROM clients ORDER BY code")
	if err != nil {
		s.fail(w, 500)
		return
	}
	projects, err := list(ctx, s.db, "SELECT id,code||' - '||name label FROM projects ORDER BY code")
	if err != nil {
		s.fail(w, 500)
		return
	}
	counts, err := invoiceCounts(ctx, s.db)
	if err != nil {
		s.fail(w, 500)
		return
	}
	rows, err := filteredInvoices(ctx, s.db, status, client, project, page)
	if err != nil {
		s.fail(w, 500)
		return
	}
	for _, row := range rows {
		row["badge"] = invoiceStatuses[row["status"].(string)]
		row["display"] = numbers(r.Context()).money(dec(row["total"].(string)))
	}
	if len(rows) > 0 {
		total := int(rows[0]["matches"].(float64))
		data["Start"], data["End"], data["Count"] = page*20+1, page*20+len(rows), total
		if page*20+len(rows) < total {
			data["Next"] = page + 1
		}
	}
	if page > 0 {
		data["Prev"] = strconv.Itoa(page - 1)
	}
	data["InvoiceList"], data["Counts"], data["Rows"] = true, counts[0], rows
	data["Status"], data["Client"], data["Project"] = status, client, project
	data["Clients"], data["Projects"], data["Statuses"] = clients, projects, invoiceStatuses
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
	s.accountPage(w, r, "operations", data, 200)
}

func invoiceCounts(ctx context.Context, q queryer) ([]obj, error) {
	return list(ctx, q, `SELECT count(*) FILTER(WHERE status='DRAFT') draft,count(*) FILTER(WHERE status='SENT') sent,
 count(*) FILTER(WHERE status='OVERDUE') overdue,count(*) FILTER(WHERE status='PAID') paid FROM invoices`)
}
func filteredInvoices(ctx context.Context, q queryer, status, client, project string, page int) ([]obj, error) {
	return list(ctx, q, `SELECT i.id,i.id_client,i.id_project,i.invoice_number num,c.name,p.name project,i.invoice_date,i.due_date,i.status,
 (i.amount+i.tax_amount)::text total,(i.amount+i.tax_amount-coalesce((SELECT sum(amount) FROM invoice_payments WHERE id_invoice=i.id),0))::text balance,
 count(*) OVER() matches FROM invoices i JOIN clients c ON c.id=i.id_client LEFT JOIN projects p ON p.id=i.id_project
 WHERE ($1::text='' OR i.status=$1) AND ($2::text='' OR i.id_client::text=$2) AND ($3::text='' OR i.id_project::text=$3)
 ORDER BY i.invoice_date DESC,i.invoice_number DESC LIMIT 20 OFFSET $4`, status, client, project, page*20)
}
