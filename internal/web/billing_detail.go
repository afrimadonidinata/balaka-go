package web

import (
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

func (s *Server) billingDetail(w http.ResponseWriter, r *http.Request, roles []string, path, num string) {
	doc, party, ready, approve, mark, title := "bill", "vendor", "APPROVED", "BILL_APPROVE", "BILL_MARK_PAID", "Tagihan"
	if path == "invoices" {
		doc, party, ready, approve, mark, title = "invoice", "client", "SENT", "INVOICE_SEND", "INVOICE_MARK_PAID", "Faktur"
	}
	sql := strings.NewReplacer("DOC", doc, "PARTY", party).Replace
	rows, err := list(r.Context(), s.db, sql(`SELECT d.id,d.status,d.notes,p.name,d.DOC_date,d.due_date,
 (d.amount+d.tax_amount)::text total,(d.amount+d.tax_amount-coalesce(sum(x.amount),0))::text balance,
 json_agg(json_build_object('date',x.payment_date,'amount',x.amount::text,'method',x.payment_method,'ref',x.reference_number)
 ORDER BY x.payment_date,x.created_at) FILTER (WHERE x.id IS NOT NULL) history
 FROM DOCs d JOIN PARTYs p ON p.id=d.id_PARTY LEFT JOIN DOC_payments x ON x.id_DOC=d.id
 WHERE d.DOC_number=$1 GROUP BY d.id,p.name`), num)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if len(rows) == 0 {
		s.fail(w, 404)
		return
	}
	d := rows[0]
	status := d["status"].(string)
	d["Status"] = invoiceStatuses[status]
	if status == "APPROVED" {
		d["Status"] = "Disetujui"
	}
	if doc == "invoice" {
		sid := cookie(r, "sid")
		s.mu.Lock()
		if u, ok := s.sessions[sid]; ok && u.invoiceNum == num {
			d["Problem"], d["Message"] = u.invoiceError, u.invoiceMessage
			u.invoiceNum, u.invoiceError, u.invoiceMessage = "", "", ""
			s.sessions[sid] = u
		}
		s.mu.Unlock()
		d["EditNotes"] = status == "DRAFT" && security.Can(roles, "INVOICE_EDIT")
		d["OpenPay"] = strings.HasSuffix(r.URL.Path, "/pay")
	}
	d["Path"], d["Doc"], d["Number"] = path, doc, num
	d["Date"] = d[doc+"_date"]
	d["Balance"] = calcMoney(dec(d["balance"].(string)))
	d["Total"] = calcMoney(dec(d["total"].(string)))
	d["Approve"] = status == "DRAFT" && security.Can(roles, approve)
	d["Pay"] = (status == ready || status == "PARTIAL" || status == "OVERDUE") && security.Can(roles, mark)
	d["Paid"] = r.URL.Query().Get("saved") == "pay" && d["history"] != nil
	s.accountPage(w, r, title+" "+num, d, 200)
}
