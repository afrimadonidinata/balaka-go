package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

func TestPartyReportAccess(t *testing.T) {
	for _, side := range []string{"client", "vendor"} {
		for _, suffix := range []string{"", "/print"} {
			for _, tc := range []struct {
				role, method, query string
				status              int
			}{
				{"", "GET", "", 403}, {"ADMIN", "POST", "", 405}, {"ADMIN", "GET", "?dateFrom=invalid", 400}, {"ADMIN", "GET", "?dateFrom=2026-03-01&dateTo=2026-02-28", 400},
			} {
				r := httptest.NewRequest(tc.method, "/statements/"+side+"/test"+suffix+tc.query, nil)
				w := httptest.NewRecorder()
				(&Server{}).partyReport(w, r, []string{tc.role})
				if w.Code != tc.status {
					t.Errorf("%s: got %d want %d", r.URL, w.Code, tc.status)
				}
			}
		}
	}
}

// StatementServiceTest fixtures. Each case runs in its own rolled-back transaction.
func checkStatementService(t *testing.T, db *pgxpool.Pool) {
	for _, side := range []struct {
		kind, doc, ready, label, code        string
		full, prior, first, last, only, dash int
	}{
		{"client", "invoice", "SENT", "Invoice", "CLI-000", 10, 5, 8, 5, 15, 5},
		{"vendor", "bill", "APPROVED", "Tagihan", "VND-000", 7, 3, 6, 4, 12, 3},
	} {
		type scenario struct {
			name                         string
			prior, charge, payment, last int
		}
		cases := []scenario{
			{"missing", 0, 0, 0, 0}, {"paid", 0, side.full, side.full, 0}, {"opening", side.prior, 0, 0, 0},
			{"chronological", 0, side.first, side.first, side.last}, {"chargeOnly", 0, side.only, 0, 0}, {"noReference", 0, side.dash, side.dash, 0},
		}
		if side.kind == "client" {
			cases = append(cases, scenario{"paymentOnly", 10, 0, 10, 0}, scenario{"running", 0, 20, 5, 0})
		}
		for _, tc := range cases {
			t.Run(side.kind+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				tx, err := db.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				sql := strings.NewReplacer("PARTY", side.kind, "DOC", side.doc).Replace
				id := "00000000-0000-0000-0000-000000000047"
				from := time.Date(2089, 2, 1, 0, 0, 0, 0, time.UTC)
				var name string
				if side.kind == "client" {
					name = "Non-existent Client"
				} else {
					name = "Non-existent Vendor"
				}
				if tc.name != "missing" {
					name = "Test " + side.kind
					if err := tx.QueryRow(ctx, sql("INSERT INTO PARTYs(code,name) VALUES($1,$2) RETURNING id::text"), side.code, name).Scan(&id); err != nil {
						t.Fatal(err)
					}
				}
				millions := func(v int) decimal.Decimal { return decimal.New(int64(v), 6) }
				insert := func(number string, day, charge, payment int) {
					if charge == 0 {
						return
					}
					status := side.ready
					if payment > 0 {
						status = "PARTIAL"
						if payment == charge {
							status = "PAID"
						}
					}
					var docID string
					if err := tx.QueryRow(ctx, sql("INSERT INTO DOCs(id_PARTY,DOC_number,DOC_date,due_date,amount,status) VALUES($1,$2,$3,$3::date+30,$4,$5) RETURNING id::text"), id, number, from.AddDate(0, 0, day), millions(charge), status).Scan(&docID); err != nil {
						t.Fatal(err)
					}
					if payment > 0 {
						var ref any = "TRF"
						if tc.name == "noReference" {
							ref = nil
						}
						if _, err := tx.Exec(ctx, sql("INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number) VALUES($1,$2,$3,'TRANSFER',$4)"), docID, from.AddDate(0, 0, 10), millions(payment), ref); err != nil {
							t.Fatal(err)
						}
					}
				}
				insert("LAST", 27, tc.last, 0)
				insert("OLD", -1, tc.prior, tc.payment)
				insert("FIRST", 0, tc.charge, tc.payment)
				s := partyStatement{Kind: side.kind, Name: name, Code: side.code, From: from, To: from.AddDate(0, 0, 27)}
				if err := s.load(ctx, tx, id); err != nil {
					t.Fatal(err)
				}
				if s.Kind != side.kind || s.Code != side.code || s.Name != name || s.From != from || s.To != from.AddDate(0, 0, 27) || !s.Opening.Equal(millions(tc.prior)) {
					t.Fatalf("statement %+v", s)
				}
				balance, i := tc.prior, 0
				for _, want := range []struct {
					label           string
					charge, payment int
				}{{side.label, tc.charge, 0}, {"Pembayaran", 0, tc.payment}, {side.label, tc.last, 0}} {
					if want.charge+want.payment == 0 {
						continue
					}
					balance += want.charge - want.payment
					if i >= len(s.Entries) {
						t.Fatalf("missing row %d", i)
					}
					e := s.Entries[i]
					i++
					if e.Label != want.label || !e.Charge.Equal(millions(want.charge)) || !e.Payment.Equal(millions(want.payment)) || !e.Balance.Equal(millions(balance)) {
						t.Fatalf("row %d: %+v", i, e)
					}
					if want.payment > 0 && tc.name == "noReference" && e.Reference != "-" {
						t.Error(e.Reference)
					}
				}
				if len(s.Entries) != i || !s.Closing.Equal(millions(balance)) {
					t.Fatalf("closing %+v", s)
				}
			})
		}
	}
}

func seedStatements(run func(string, ...any)) {
	run(`INSERT INTO clients(code,name) VALUES ('SC','Klien Laporan'),('SD','Klien Default');
 INSERT INTO vendors(code,name) VALUES ('SV','Vendor Laporan');
 INSERT INTO invoices(id_client,invoice_number,invoice_date,due_date,amount,tax_amount,status)
 SELECT id,num,day,day+30,base,tax,state FROM clients CROSS JOIN (VALUES
 ('I-JAN',date '2089-01-10',5000000,0,'PARTIAL'),('I-FEB','2089-02-05',8000000,880000,'PARTIAL'),
 ('I-SAME','2089-02-10',2000000,0,'SENT'),('I-DRAFT','2089-02-15',777000,0,'DRAFT'),
 ('I-CANCEL','2089-02-16',666000,0,'CANCELLED'),('I-MAR','2089-03-05',500000,0,'SENT')
 ) f(num,day,base,tax,state) WHERE code='SC';
 INSERT INTO invoice_payments(id_invoice,payment_date,amount,payment_method,reference_number)
 SELECT id,day,value,'TRANSFER',ref FROM invoices JOIN (VALUES
 ('I-JAN',date '2089-01-20',2000000,'TRF-JAN'),('I-FEB','2089-02-10',3000000,'TRF-FEB-1'),
 ('I-JAN','2089-02-20',1000000,'TRF-FEB-2')) f(num,day,value,ref) ON invoice_number=num;
 INSERT INTO bills(id_vendor,bill_number,bill_date,due_date,amount,tax_amount,status)
 SELECT id,num,day,day+30,base,tax,state FROM vendors CROSS JOIN (VALUES
 ('B-JAN',date '2089-01-15',4000000,0,'PARTIAL'),('B-FEB','2089-02-12',2000000,220000,'PAID'),
 ('B-DRAFT','2089-02-14',999000,0,'DRAFT')) f(num,day,base,tax,state) WHERE code='SV';
 INSERT INTO bill_payments(id_bill,payment_date,amount,payment_method,reference_number)
 SELECT id,day,value,'TRANSFER',ref FROM bills JOIN (VALUES
 ('B-JAN',date '2089-01-25',1500000,'TRF-V-JAN'),('B-FEB','2089-02-20',2220000,'TRF-V-FEB')) f(num,day,value,ref) ON bill_number=num;`)
}
