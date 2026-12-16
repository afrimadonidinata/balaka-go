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
	rows, err := list(r.Context(), s.db, sql(`SELECT d.id,d.status,coalesce(sum(x.amount),0)::text paid,d.notes,p.name,p.code,d.DOC_date,d.due_date,
 (d.amount+d.tax_amount)::text total,(d.amount+d.tax_amount-coalesce(sum(x.amount),0))::text balance,
 json_agg(json_build_object('date',to_char(x.payment_date,'DD Mon YYYY'),'tax',coalesce(to_jsonb(x)->>'pph23_withheld','0'),'amount',x.amount::text,'method',x.payment_method,'ref',x.reference_number)
 ORDER BY x.payment_date,x.created_at) FILTER (WHERE x.id IS NOT NULL) history
 FROM DOCs d JOIN PARTYs p ON p.id=d.id_PARTY LEFT JOIN DOC_payments x ON x.id_DOC=d.id
 WHERE d.DOC_number=$1 GROUP BY d.id,p.name,p.code`), num)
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
	sid := cookie(r, "sid")
	s.mu.Lock()
	if u, ok := s.sessions[sid]; ok && u.invoiceNum == path+"/"+num {
		d["Problem"], d["Message"] = u.invoiceError, u.invoiceMessage
		u.invoiceNum, u.invoiceError, u.invoiceMessage = "", "", ""
		s.sessions[sid] = u
	}
	s.mu.Unlock()
	if paid := dec(d["paid"].(string)); paid.IsPositive() {
		d["PaidAmount"] = calcMoney(paid)
	}
	history, _ := d["history"].([]any)
	for _, row := range history {
		h := row.(map[string]any)
		for _, key := range []string{"amount", "tax"} {
			h[key] = calcMoney(dec(h[key].(string)))
		}
		if label := paymentLabels[h["method"].(string)]; label != "" {
			h["method"] = label
		}
	}
	if doc == "invoice" {
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
		var projectCode, projectName string
		lines, err := list(r.Context(), s.db, `SELECT description,quantity::text,unit_price::text,tax_rate::text,amount::text FROM invoice_lines WHERE id_invoice=$1 ORDER BY line_order,id`, d["id"])
		if err != nil {
			s.fail(w, 500)
			return
		}
		for _, l := range lines {
			for _, k := range []string{"amount", "unit_price"} {
				l[k] = calcMoney(dec(l[k].(string)))
			}
		}
		d["Lines"] = lines
		if err := s.db.QueryRow(r.Context(), `SELECT coalesce(p.code,''),coalesce(p.name,'') FROM invoices i LEFT JOIN projects p ON p.id=i.id_project WHERE i.id=$1`, d["id"]).Scan(&projectCode, &projectName); err != nil {
			s.fail(w, 500)
			return
		}
		d["ProjectCode"], d["ProjectName"] = projectCode, projectName
		edit := security.Can(roles, "INVOICE_EDIT")
		d["Cancel"] = edit && status != "CANCELLED" && status != "PAID"
		d["Delete"] = edit && (status == "DRAFT" || status == "CANCELLED")
		d["EditNotes"] = status == "DRAFT" && security.Can(roles, "INVOICE_EDIT")
		d["OpenPay"] = strings.HasSuffix(r.URL.Path, "/pay")
	}
	d["Path"], d["Doc"], d["Number"] = path, doc, num
	d["Date"] = d[doc+"_date"]
	d["Balance"] = calcMoney(dec(d["balance"].(string)))
	d["Total"] = calcMoney(dec(d["total"].(string)))
	d["Approve"] = status == "DRAFT" && security.Can(roles, approve)
	d["Pay"] = (status == ready || status == "PARTIAL" || status == "OVERDUE") && security.Can(roles, mark)
	var methods []obj
	for _, code := range []string{"TRANSFER", "CASH", "CHECK", "CREDIT_CARD", "EWALLET", "OTHER"} {
		methods = append(methods, obj{"Code": code, "Label": paymentLabels[code]})
	}
	d["Methods"] = methods
	d["ShowBalance"] = status != "PAID"
	s.accountPage(w, r, title+" "+num, d, 200)
}

var paymentLabels = map[string]string{"TRANSFER": "Transfer Bank", "CASH": "Tunai", "CHECK": "Cek/Giro", "CREDIT_CARD": "Kartu Kredit", "EWALLET": "E-Wallet", "OTHER": "Lainnya"}
