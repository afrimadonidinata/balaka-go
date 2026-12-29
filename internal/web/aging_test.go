package web

import (
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestAgingAccess(t *testing.T) {
	for _, kind := range []string{"receivables", "payables"} {
		w := httptest.NewRecorder()
		(&Server{}).aging(w, httptest.NewRequest("GET", "/reports/aging/"+kind+"/export/csv", nil), []string{"STAFF"})
		if w.Code != 403 {
			t.Fatal("export permission", w.Code)
		}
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

func checkAgingHistory(t *testing.T, f *authFixture, run func(string, ...any)) {
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	for _, invoice := range []bool{true, false} {
		sql := agingNames(invoice).Replace
		ready := "APPROVED"
		if invoice {
			ready = "SENT"
		}
		run(strings.ReplaceAll(sql(`
 INSERT INTO PARTYs(code,name) VALUES('HIST','Historical'),('OTHER','Other');
 INSERT INTO DOCs(DOC_number,id_PARTY,DOC_date,due_date,amount,status)
 SELECT num,id,dt::date,due::date,amt,state FROM PARTYs JOIN
 (VALUES ('HIST','DEC','2024-12-20','2024-12-31',1000000,'PAID'),
 ('HIST','MAR','2025-03-01','2025-03-31',300000,'READY'),
 ('HIST','DRAFT','2024-01-01','2024-02-01',999,'DRAFT'),
 ('OTHER','APR','2025-04-01','2025-04-30',100000,'READY')) v(k,num,dt,due,amt,state) ON code=k;
 INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method)
 SELECT id,dt::date,amt,'TRANSFER' FROM DOCs CROSS JOIN (VALUES ('2025-01-15',400000),('2025-02-15',600000)) x(dt,amt) WHERE DOC_number='DEC';
 INSERT INTO balaka_aging_adjustments(kind,document_id,reference,effective,reason,amount)
 SELECT 'DOC',id,ref,dt::date,reason,amt FROM DOCs CROSS JOIN (VALUES
 ('C','2025-04-02','credit',200000),('R','2025-04-03','reversal',200000),('W','2025-04-04','write_off',300000)) x(ref,dt,reason,amt) WHERE DOC_number='MAR'`), "READY", ready))
	}
	// Independent balanced postings, including an unmatched manual entry in April.
	run(`WITH tx AS (INSERT INTO transactions(id,transaction_number,transaction_date,id_journal_template,amount,description,status,posted_at,created_by)
 SELECT gen_random_uuid(),'H-'||dt,dt::date,(SELECT id FROM journal_templates LIMIT 1),amt,'Test','POSTED',now(),'wizard'
 FROM (VALUES ('2024-12-20',1000000),('2025-01-15',400000),('2025-02-15',600000),('2025-03-01',300000),('2025-04-01',1)) v(dt,amt)
 RETURNING id,transaction_number,transaction_date,amount)
 INSERT INTO journal_entries(id,id_transaction,id_account,journal_number,line_order,debit_amount,credit_amount,posted_at,created_by)
 SELECT gen_random_uuid(),tx.id,CASE WHEN ar THEN id_receivable_account ELSE id_payable_account END,
 transaction_number||ord,ord,CASE WHEN debit THEN tx.amount ELSE 0 END,CASE WHEN debit THEN 0 ELSE tx.amount END,now(),'wizard'
 FROM tx CROSS JOIN company_config CROSS JOIN (VALUES (true,1),(false,2)) v(ar,ord)
 CROSS JOIN LATERAL (SELECT ar=(transaction_date NOT BETWEEN '2025-01-01' AND '2025-02-28') AS debit) d`)
	for _, kind := range []string{"receivables", "payables"} {
		for _, tc := range []struct {
			date, total string
			bucket      int
		}{
			{"2024-12-19", "0", 0},
			{"2024-12-20", "1000000", 0},
			{"2024-12-31", "1000000", 0},
			{"2025-01-15", "600000", 1},
			{"2025-01-31", "600000", 2},
			{"2025-02-15", "0", 0},
			{"2025-02-28", "0", 0},
			{"2025-03-31", "300000", 0},
			{"2025-04-01", "400000", 0},
			{"2025-04-02", "200000", 0},
			{"2025-04-03", "400000", 0},
			{"2025-04-04", "100000", 0},
			{"2024-12-31", "1000000", 0},
		} {
			var v agingReport
			body := f.send("GET", "/reports/api/aging/"+kind+"?asOfDate="+tc.date, "", 200).Body
			if err := json.Unmarshal(body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			if v.Totals[5].String() != tc.total || !v.Configured || v.Incomplete || (tc.date < "2025-04" && (v.Totals[tc.bucket].String() != tc.total || !v.Difference.IsZero())) || (tc.date == "2025-04-01" && (len(v.Rows) != 2 || v.Difference.String() != "99999")) {
				t.Fatal(kind, tc.date, body.String())
			}
		}
	}
	// A later cancellation and physical deletion cannot erase the April position.
	for _, invoice := range []bool{true, false} {
		kind := "payables"
		key := "APR"
		if invoice {
			kind = "receivables"
			key = f.scalar("SELECT id::text FROM invoices WHERE invoice_number='APR'")
		}
		sql := agingNames(invoice).Replace
		run(sql(`INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method)
        SELECT id,'2025-04-03',25000,'TRANSFER' FROM DOCs WHERE DOC_number='APR';
        UPDATE DOCs SET status='PARTIAL' WHERE DOC_number='APR'`))
		run(cancelDocumentSQL(invoice), key)
		checkArchived := func() {
			for _, dt := range []string{"2025-04-04", f.scalar("SELECT current_date::text")} {
				var report agingReport
				body := f.send("GET", "/reports/api/aging/"+kind+"?asOfDate="+dt, "", 200).Body
				if err := json.Unmarshal(body.Bytes(), &report); err != nil {
					t.Fatal(err)
				}
				want := "0"
				if dt == "2025-04-04" {
					want = "75000"
				}
				if report.Totals[5].String() != want {
					t.Fatal(kind, dt, body.String())
				}
			}
		}
		checkArchived()
		// Simulate removal of source rows in FK-safe order. Normal UI deletion is restricted.
		run(sql(`DELETE FROM DOC_payments WHERE id_DOC IN (SELECT id FROM DOCs WHERE DOC_number='APR');
 DELETE FROM DOCs WHERE DOC_number='APR'`))
		checkArchived()
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		srv := httptest.NewServer(f.h)
		defer srv.Close()
		if out, err := exec.CommandContext(t.Context(), "node", "../../browser/aging.mjs", srv.URL, "history").CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	checkAgingExceptions(t, f, run)
}

func checkAgingExceptions(t *testing.T, f *authFixture, run func(string, ...any)) {
	run("UPDATE company_config SET id_receivable_account=NULL,id_payable_account=NULL")
	for _, invoice := range []bool{true, false} {
		sql := agingNames(invoice).Replace
		kind, key := "payables", "DRAFT"
		if invoice {
			kind = "receivables"
			key = f.scalar("SELECT id::text FROM invoices WHERE invoice_number='DRAFT'")
		}
		run(cancelDocumentSQL(invoice), key)
		run(sql(`
 INSERT INTO DOCs(DOC_number,id_PARTY,DOC_date,due_date,amount,status,paid_at)
 SELECT 'MANUAL',id,'2024-01-01','2024-01-31',1000.75,'PAID','2024-01-05' FROM PARTYs WHERE code='HIST';
 INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method)
 SELECT id,dt::date,amt,'TRANSFER' FROM DOCs CROSS JOIN (VALUES ('2024-01-03',100),('2024-01-10',50)) p(dt,amt) WHERE DOC_number='MANUAL';
 INSERT INTO balaka_aging_adjustments(kind,document_id,reference,effective,reason,amount)
 SELECT 'DOC',id,ref,dt::date,reason,200 FROM DOCs CROSS JOIN (VALUES
 ('C','2024-01-05','credit'),('R','2024-01-07','reversal')) a(ref,dt,reason) WHERE DOC_number='MANUAL'`))
		api := func(dt string) agingReport {
			var v agingReport
			body := f.send("GET", "/reports/api/aging/"+kind+"?asOfDate="+dt, "", 200).Body
			if err := json.Unmarshal(body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			if v.Configured || v.Ledger != nil || v.Difference != nil {
				t.Fatal("missing account", body.String())
			}
			return v
		}
		for dt, want := range map[string]string{"2024-01-04": "900.75", "2024-01-05": "0", "2024-01-07": "200", "2024-01-10": "150"} {
			v := api(dt)
			if v.Incomplete || v.Totals[5].String() != want {
				t.Fatal(kind, dt, v)
			}
		}
		path := "/reports/aging/" + kind
		if !strings.Contains(f.send("GET", path+"?asOfDate=2024-01-04", "", 200).Body.String(), "Rp 900,75") {
			t.Fatal("fractional summary")
		}
		for _, mode := range []string{"bad", "export/pdf", "print/extra"} {
			f.send("GET", path+"/"+mode, "", 404)
		}
		for _, status := range []string{"PAID", "CANCELLED"} {
			run(sql("UPDATE DOCs SET status=$1,paid_at=NULL WHERE DOC_number='MANUAL'"), status)
			if !api("2024-01-06").Incomplete {
				t.Fatal(kind, status)
			}
			for mode, warning := range map[string]string{"": "Akun buku besar belum diatur", "/export/csv": "Akun belum diatur"} {
				text := f.send("GET", path+mode+"?asOfDate=2024-01-06", "", 200).Body.String()
				if !strings.Contains(text, warning) || !strings.Contains(text, "Riwayat tidak lengkap") || strings.Contains(text, "Selisih") {
					t.Fatal(kind, status, mode, "unexpected reconciliation")
				}
			}
		}
	}
}

func TestAgingCSVLabels(t *testing.T) {
	for _, prefix := range []string{"=", "+", "-", "@"} {
		for _, space := range []string{"", " \t"} {
			label := space + prefix + "1"
			r := agingReport{}
			r.add(agingItem{Code: label, Name: label, Number: label})
			w := httptest.NewRecorder()
			r.export(w, "receivables")
			reader := csv.NewReader(w.Body)
			reader.FieldsPerRecord = -1
			records, err := reader.ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			for _, record := range [][]string{records[2][:2], records[len(records)-1][:3]} {
				for _, got := range record {
					if got != "'"+label {
						t.Fatalf("unsafe CSV %q", got)
					}
				}
			}
		}
	}
}
