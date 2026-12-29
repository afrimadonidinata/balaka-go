package web

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

func checkTaxCredit(t *testing.T, f *authFixture) {
	ctx := t.Context()
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	company := f.scalar("SELECT 'id='||id||'&version='||row_version FROM company_config")
	f.send("POST", "/settings/company", "_csrf=testcsrf&companyName=Test&month=1&npwp=1234567890123456&"+company, 303)
	account := func(code, amount string) line {
		return entry(f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code), dec(amount))
	}
	ar := account("1.1.10", "1000000")
	revenue := account("4.1.02", "-1000000")
	bank := account("1.1.02", "980000")
	credit := account("1.1.26", "20000")
	paid := account("1.1.10", "-1000000")
	var id string
	err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		if _, err := book(ctx, tx, "wizard", "2024-12-10", "Akrual", ar, revenue); err != nil {
			return err
		}
		var err error
		id, err = book(ctx, tx, "wizard", "2025-02-10", "Impor", bank, credit, paid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	const snapshot = "SELECT jsonb_agg(j ORDER BY id)::text FROM journal_entries j"
	before := f.scalar(snapshot)
	const path = "/tax/spt?year="
	check := func(year, amt, note string) {
		t.Helper()
		body := f.send("GET", path+year, "", 200).Body.String()
		if !strings.Contains(body, "Kredit PPh 23</th><td>"+amt+".00</td>") || !strings.Contains(body, note) {
			t.Fatal(year, amt, note, body[max(0, len(body)-850):])
		}
	}
	check("2025", "0", "Belum diverifikasi")
	f.send("GET", "/tax", "", 200)
	link := "_csrf=testcsrf&id=" + id + "&proof=bp-144&date=2025-02-10&npwp=1234567890123456&amount=20000"
	for _, bad := range []string{"proof=", "proof=%21", "npwp=2234567890123456", "date=2024-12-31", "amount=10000"} {
		code := 409
		if bad == "proof=" {
			code = 400
		}
		f.send("POST", "/tax/credit", bad+"&"+link, code)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			results <- pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
				return linkCredit(ctx, tx, pgx.NamedArgs{"id": id, "proof": "bp-144", "date": "2025-02-10", "npwp": "1234567890123456", "amount": "20000", "actor": "wizard"})
			})
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if f.scalar("SELECT count(*)::text FROM balaka_pph23_credits") != "1" {
		t.Fatal("duplicate credit")
	}
	f.send("POST", "/tax/credit", "proof=OTHER&"+link, 409)
	check("2025", "0", "PENDING")
	proof := f.scalar("SELECT id::text FROM balaka_pph23_credits")
	review := func(action string) {
		f.send("POST", "/tax/review-credit", "_csrf=testcsrf&id="+proof+"&decision="+action+"&reason=checked", 303)
	}
	review("VERIFIED")
	f.send("POST", "/tax/credit", link, 303)
	check("2024", "0", "1000000.00")
	check("2025", "20000", "Selisih buku besar − kredit SPT · 0.00")
	if before != f.scalar(snapshot) {
		t.Fatal("journal changed")
	}
	x, err := excelize.OpenReader(f.send("GET", path+"2025&xlsx", "", 200).Body)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	rows, err := x.GetRows("Sheet1")
	if err != nil || rows[8][1] != "20000.00" || !strings.Contains(rows[len(rows)-1][0], "BP-144") {
		t.Fatal(rows, err)
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		srv := httptest.NewServer(f.h)
		defer srv.Close()
		if out, e := exec.CommandContext(ctx, "node", "../../browser/tax-credit.mjs", srv.URL).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
	}
	accountOffset := account("1.1.10", "-20000")
	var second string
	if err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		var e error
		second, e = book(ctx, tx, "wizard", "2025-02-11", "Duplicate certificate", credit, accountOffset)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	f.send("POST", "/tax/credit", strings.Replace(link, id, second, 1), 409)
	check("2025", "20000", "Selisih buku besar − kredit SPT · 20000.00")
	for _, status := range []string{"DRAFT", "VOID"} {
		run("UPDATE transactions SET status=$1 WHERE id=$2", status, id)
		check("2025", "0", "dikecualikan")
	}
	run("UPDATE transactions SET status='POSTED' WHERE id=$1", id)
	run("UPDATE company_config SET npwp='2234567890123456'")
	check("2025", "0", "dikecualikan")
	run("UPDATE company_config SET npwp='1234567890123456'")
	review("REVERSED")
	check("2025", "0", "REVERSED")
	f.send("POST", "/tax/credit", "proof=NEW&"+link, 303)
	proof = f.scalar("SELECT id::text FROM balaka_pph23_credits WHERE proof='NEW'")
	review("REJECTED")
	check("2025", "0", "REJECTED")
}
