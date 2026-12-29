package web

import (
	"github.com/jackc/pgx/v5"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func checkSettlements(t *testing.T, f *authFixture, run func(string, ...any)) {
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	ctx := t.Context()
	bank := f.scalar("SELECT id::text FROM chart_of_accounts WHERE active AND is_cash_bank AND NOT is_header ORDER BY account_code LIMIT 1")
	run("INSERT INTO fiscal_periods(year,month,status) VALUES(2025,3,'MONTH_CLOSED') ON CONFLICT(year,month) DO UPDATE SET status='MONTH_CLOSED'")
	for _, kind := range []string{"invoice", "bill"} {
		t.Log(kind)
		d := accrual{kind: kind}
		report, ready, acct, tax := "receivables", "SENT", "4.1.02", "1.1.26"
		if kind == "bill" {
			report, ready, acct, tax = "payables", "APPROVED", "5.1.20", "2.1.21"
		}
		run(d.sql("INSERT INTO PARTYs(code,name,npwp) VALUES('P131','Synthetic','012345678912345')"))
		d.id = f.scalar(d.sql("INSERT INTO DOCs(DOC_number,id_PARTY,DOC_date,due_date,amount,status) SELECT 'REF131',id,'2025-01-02','2025-01-31',1000000,$1 FROM PARTYs WHERE code='P131' RETURNING id::text"), ready)
		control := f.scalar(d.sql("SELECT id_CONTROL_account::text FROM company_config"))
		offset := f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", acct)
		journal := func(date, ref string, lines ...line) string {
			var id string
			if err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { var e error; id, e = book(ctx, tx, "wizard", date, ref, lines...); return e }); err != nil {
				t.Fatal(err)
			}
			return f.scalar("UPDATE transactions SET reference_number=$1 WHERE id=$2 RETURNING transaction_number", ref, id)
		}
		path := "/settlements/" + kind + "/" + d.id
		api := path + "?format=json"
		post := func(body string, status int) string {
			t.Helper()
			return f.send("POST", api, "_csrf=testcsrf&"+body, status).Body.String()
		}
		payment := "action=pay&date=2025-01-15&amount=400000&reference=P1&bank=" + bank
		post(payment, 409)
		run(d.sql("UPDATE DOCs SET status='DRAFT' WHERE id=$1"), d.id)
		post("action=link", 409)
		run(d.sql("UPDATE DOCs SET status=$2 WHERE id=$1"), d.id, ready)
		sign := d.signed(dec("1000000"))
		num := journal("2024-12-20", "REF131", entry(control, sign), entry(offset, sign.Neg()))
		if kind == "bill" {
			legacy := f.scalar(d.sql("INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number) VALUES($1,'2025-01-15',400000,'TRANSFER','P1') RETURNING id::text"), d.id)
			run("UPDATE bills SET status='PARTIAL' WHERE id=$1", d.id)
			run("UPDATE bill_payments SET payment_date='2024-12-19' WHERE id=$1", legacy)
			if !strings.Contains(post("action=link&journal="+num, 409), "payment_before_recognition") {
				t.Fatal("early payment linked")
			}
			run("UPDATE bill_payments SET payment_date='2025-01-15' WHERE id=$1", legacy)
			payment += "&legacy=" + legacy
			if !strings.Contains(f.send("GET", path, "", 200).Body.String(), "Perlu rekonsiliasi") {
				t.Fatal("missing legacy warning")
			}
		}
		post("action=link&journal="+num, 200)
		post("action=link&journal="+num, 409)
		w := httptest.NewRecorder()
		(&Server{}).settlement(w, httptest.NewRequest("POST", api, nil), "reader", []string{"AUDITOR"})
		if w.Code != 403 {
			t.Fatal("unauthorized payment", w.Code)
		}
		post(strings.Replace(payment, bank, offset, 1), 409)
		post(strings.Replace(payment, "2025-01-15", "2024-12-19", 1), 409)
		post(payment+"&journal="+num, 409)
		post(strings.Replace(payment, "2025-01", "2025-03", 1), 409)
		post(strings.Replace(payment, "400000", "1000001", 1), 409)
		sign = d.signed(dec("400000"))
		imported := journal("2025-01-15", "P1", entry(bank, sign), entry(control, sign.Neg()))
		post(payment, 409)
		payment += "&journal=" + imported
		post(payment, 200)
		post(payment, 200)
		final := "action=pay&date=2025-02-15&amount=600000&reference=P2&bank=" + bank + "&rate=2&base=600000&object=24-104-01"
		post(final, 409)
		final += "&proof=BUKTI-" + kind
		post(strings.Replace(final, "rate=2", "rate=5", 1), 409)
		// Force a late failure, after journal and payment creation, and verify rollback.
		run("ALTER TABLE tax_transaction_details ADD CONSTRAINT reject_test_proof CHECK (bupot_number <> 'FAIL131')")
		post(strings.Replace(final, "BUKTI-"+kind, "FAIL131", 1), 409)
		run("ALTER TABLE tax_transaction_details DROP CONSTRAINT reject_test_proof")
		if f.scalar(d.sql("SELECT count(*)::text FROM DOC_payments WHERE id_DOC=$1"), d.id) != "1" {
			t.Fatal("failed payment persisted")
		}
		results := make(chan error, 2)
		for range 2 {
			go func() {
				results <- pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
					_, err := d.apply(ctx, tx, "wizard", settlementInput{Action: "pay", Date: "2025-02-15", Amount: "600000", Reference: "P2", Bank: bank, Rate: "2", Base: "600000", Object: "24-104-01", Proof: "BUKTI-" + kind})
					return err
				})
			}()
		}
		for range 2 {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		post(final, 200)
		if kind == "invoice" {
			run("UPDATE company_config SET npwp='1234567890123456'")
			// A legacy link predating native reconciliation must not double the credit.
			run(`INSERT INTO balaka_pph23_credits(journal,company,taxpayer,proof,issued,amount,actor,status)
 SELECT s.journal,c.id,c.npwp,'BUKTI-INVOICE',s.effective,s.withheld,'wizard','VERIFIED' FROM balaka_settlements s CROSS JOIN company_config c WHERE s.reference='P2'`)
			body := f.send("GET", "/tax/spt?year=2025", "", 200).Body.String()
			if !strings.Contains(body, "Kredit PPh 23</th><td>12.000</td>") || !strings.Contains(body, "dikecualikan") {
				t.Fatal("duplicate native credit")
			}
		}
		post(strings.Replace(final, "600000", "599999", 1), 409)
		if f.scalar(d.sql("SELECT status FROM DOCs WHERE id=$1"), d.id) != "PAID" {
			t.Fatal("not fully settled")
		}
		if f.scalar("SELECT count(*)::text FROM transactions WHERE source_document_id=$1 AND status='POSTED'", d.id) != "3" {
			t.Fatal("unexpected posting count")
		}
		if f.scalar("SELECT count(*)::text FROM balaka_settlements WHERE document_id=$1", d.id) != "2" {
			t.Fatal("double posting")
		}
		for code, want := range map[string]string{acct: "-1000000", tax: "12000", "bank": "988000"} {
			got := f.scalar(`SELECT coalesce(sum(j.debit_amount-j.credit_amount),0)::text`+postedSQL+` AND source_document_id=$1 AND (a.account_code=$2 OR ($2='bank' AND a.id=$3))`, d.id, code, bank)
			if !dec(got).Equal(d.signed(dec(want))) {
				t.Fatal(code, got)
			}
		}
		checkBalance := func(dt, want string) {
			t.Helper()
			v := f.json("GET", "/reports/api/aging/"+report+"?asOfDate="+dt, "", 200)
			if v["Difference"] != "0" || v["Ledger"] != want {
				t.Fatal(dt, v)
			}
			if !strings.Contains(f.send("GET", "/reports/aging/"+report+"/export/csv?asOfDate="+dt, "", 200).Body.String(), "Buku besar,"+want+".00") {
				t.Fatal(dt)
			}
			party := "client"
			if kind == "bill" {
				party = "vendor"
			}
			end, _ := time.Parse(time.DateOnly, dt)
			stmt := partyStatement{Kind: party, From: time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC), To: end}
			partyID := f.scalar(d.sql("SELECT id_PARTY::text FROM DOCs WHERE id=$1"), d.id)
			if err := stmt.load(ctx, f.db, partyID); err != nil || stmt.Closing.String() != want {
				t.Fatal(dt, stmt.Closing, err)
			}
		}
		checkBalance("2024-12-31", "1000000")
		checkBalance("2025-01-31", "600000")
		checkBalance("2025-02-28", "0")
		if os.Getenv("BROWSER_TESTS") == "1" {
			srv := httptest.NewServer(f.h)
			out, err := exec.CommandContext(ctx, "node", "../../browser/settlement.mjs", srv.URL, path).CombinedOutput()
			srv.Close()
			if err != nil {
				t.Fatal(err, string(out))
			}
		}
		if kind == "invoice" {
			f.send("POST", "/bank-reconciliation", "_csrf=testcsrf&account="+bank+"&number=131&opening=0&closing=988000&csv="+url.QueryEscape("2025-01-15,P1,0,400000\n2025-02-15,P2,0,588000"), 303)
			if f.scalar("SELECT count(*)::text FROM reconciliation_items WHERE match_status='MATCHED'") != "2" {
				t.Fatal("bank matches")
			}
		}
		if os.Getenv("BROWSER_TESTS") != "1" {
			post("action=reverse&reference=P2&date=2025-04-01&reason=Correction", 200)
		}
		if f.scalar("SELECT (sum(tax_amount)=0)::text FROM tax_transaction_details WHERE bupot_number=$1", "BUKTI-"+kind) != "true" {
			t.Fatal("tax reversal")
		}
		checkBalance("2025-02-28", "0")
		checkBalance("2025-04-01", "600000")
		if !strings.Contains(f.send("GET", "/tax/spt?year=2025", "", 200).Body.String(), "Kredit PPh 23</th><td>0</td>") {
			t.Fatal("reversed credit")
		}
		// Different document, same bank movement. No second posting allowed.
		if kind == "bill" {
			other := f.scalar("INSERT INTO bills(bill_number,id_vendor,bill_date,due_date,amount,status) SELECT 'OTHER131',id,'2025-01-01','2025-01-31',400000,'APPROVED' FROM vendors WHERE code='P131' RETURNING id::text")
			api = "/settlements/bill/" + other + "?format=json"
			n := journal("2025-01-01", "OTHER131", entry(control, sign), entry(offset, sign.Neg()))
			post("action=link&journal="+n, 200)
			post("action=pay&date=2025-01-15&amount=400000&reference=P1&bank="+bank, 409)
		}
	}
}
