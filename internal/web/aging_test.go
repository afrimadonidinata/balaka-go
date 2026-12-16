package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgingAccess(t *testing.T) {
	for _, kind := range []string{"receivables", "payables"} {
		for _, tc := range []struct {
			method, role string
			want         int
		}{{"GET", "", 403}, {"POST", "ADMIN", 405}} {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(tc.method, "/reports/aging/"+kind, nil)
			(&Server{}).aging(w, r, []string{tc.role})
			if w.Code != tc.want {
				t.Errorf("%s %s got %d want %d", tc.method, kind, w.Code, tc.want)
			}
		}
	}
}

// Seed the two sides of AgingReportTest after the other browser scenarios
// have settled their invoices and bills.
func seedAging(run func(string, ...any)) {
	for _, side := range []struct{ doc, party, ready, code, name string }{
		{"invoice", "client", "SENT", "AR", "Klien Umur"}, {"bill", "vendor", "APPROVED", "AP", "Vendor Umur"},
	} {
		sql := strings.NewReplacer("DOC", side.doc, "PARTY", side.party, "READY", side.ready).Replace
		run(sql("INSERT INTO PARTYs(code,name) VALUES($1,$2)"), side.code, side.name)
		run(sql(`INSERT INTO DOCs(DOC_number,id_PARTY,DOC_date,due_date,amount,tax_amount,status)
 SELECT code||'-'||days||'-'||state,id,date '2088-06-30'-days-30,date '2088-06-30'-days,base,tax,state
 FROM PARTYs CROSS JOIN (VALUES
 ('both',-15,1000000,110000,'READY'),('both',20,2000000,0,'PARTIAL'),
 ('both',29,700000,0,'PAID'),('both',29,900000,0,'DRAFT'),('both',40,800000,0,'CANCELLED'),
 ('AR',46,3000000,0,'READY'),('AR',76,4000000,0,'READY'),('AR',150,5000000,0,'READY'),
 ('AP',45,2500000,0,'READY'),('AP',150,3000000,0,'READY')
 ) f(side,days,base,tax,state)
 WHERE code=$1 AND side IN ('both',code)`), side.code)
		run(sql(`INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number)
 SELECT id, CASE status WHEN 'PAID' THEN date '2088-06-20' ELSE date '2088-06-25' END,
 CASE status WHEN 'PAID' THEN 700000 ELSE 500000 END,'TRANSFER',DOC_number
 FROM DOCs WHERE DOC_number LIKE $1 AND status IN ('PAID','PARTIAL')`), side.code+"-%")
	}
	run(`INSERT INTO clients(code,name) VALUES('AB','Klien Batas'),('AG','Klien Geser'),('AL','Klien Lunas');
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,status)
 SELECT code||'-'||days,id,date '2088-06-30'-days-30,date '2088-06-30'-days,base,
 CASE code WHEN 'AL' THEN 'PAID' ELSE 'SENT' END
 FROM clients JOIN (VALUES ('AB',0,100000),('AB',30,200000),('AB',31,300000),('AB',60,400000),
 ('AB',61,500000),('AB',90,600000),('AB',91,700000),('AG',-15,1000000),('AG',20,2000000),
 ('AG',76,4000000),('AL',10,600000)) f(client,days,base) ON code=client;
 INSERT INTO invoice_payments(id_invoice,payment_date,amount,payment_method,reference_number)
 SELECT id,'2088-06-29',600000,'TRANSFER','TRF-S' FROM invoices WHERE invoice_number='AL-10'`)
}
