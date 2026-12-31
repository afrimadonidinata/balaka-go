package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func checkHistoricalPayroll(t *testing.T, f *authFixture) {
	ctx := t.Context()
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := f.db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO employees(employee_id,name,hire_date,ptkp_status) VALUES('OLD','Synthetic','2024-01-01','K_3')`)
	staff := f.scalar("SELECT id::text FROM employees WHERE employee_id='OLD'")
	f.send("POST", "/payroll/resign", "_csrf=testcsrf&id="+staff+"&date=2025-01-31", 303)
	for date, amount := range map[string]string{"2024-01-01": "10000000", "2025-01-01": "20000000"} {
		f.send("POST", "/employees/salary", "_csrf=testcsrf&id="+staff+"&date="+date+"&amount="+amount, 303)
	}
	f.send("POST", "/payroll/profile", "_csrf=testcsrf&id="+staff+"&date=2024-01-01&ptkp=TK_0&risk=2&benefit=1000", 303)
	f.send("POST", "/payroll/profile", "_csrf=testcsrf&id="+staff+"&date=2025-01-01&ptkp=K_3&risk=4&benefit=5000", 303)
	calc := func(date string, status int) {
		t.Helper()
		f.send("POST", "/payroll/calculate", "_csrf=testcsrf&date="+date+"&risk=1&bonus=0&thr=0&benefit=0", status)
	}
	exec("DELETE FROM payroll_runs WHERE payroll_period='2024-02' AND status='APPROVED'")
	calc("2024-01-01", 409)
	calc("2024-02-01", 409)
	calc("2025-02-01", 409)
	if f.scalar("SELECT count(*)::text FROM payroll_runs") != "0" {
		t.Fatal("unsupported payroll persisted")
	}
	calc("2024-03-01", 303)
	verify := func() {
		t.Helper()
		if f.scalar(`SELECT count(*)::text FROM payroll_details d JOIN payroll_runs r ON r.id=d.id_payroll_run WHERE payroll_period='2024-03' AND base_salary=10000000 AND benefit_in_kind=1000 AND jkk_risk_class=2 AND d.notes='TK_0 TER-2024/JP-2024-03'`) != "1" {
			t.Fatal("historical snapshot")
		}
	}
	verify()
	run := f.scalar("SELECT id::text FROM payroll_runs WHERE payroll_period='2024-03'")
	exec("UPDATE employees SET ptkp_status='K_1' WHERE employee_id='OLD'")
	f.send("POST", "/payroll/"+run+"/recalculate", "_csrf=testcsrf", 200)
	verify()
	f.send("POST", "/payroll/approve", "_csrf=testcsrf&id="+run, 303)
	f.send("POST", "/payroll/post", "_csrf=testcsrf&id="+run, 303)
	exec("UPDATE employees SET ptkp_status='K_2' WHERE employee_id='OLD'")
	verify()
	acct := func(code string) string {
		return f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code)
	}
	post := func(date string, lines ...line) string {
		t.Helper()
		var id string
		if err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
			var e error
			id, e = book(ctx, tx, "wizard", date, "Synthetic", lines...)
			return e
		}); err != nil {
			t.Fatal(err)
		}
		return f.scalar("SELECT transaction_number FROM transactions WHERE id=$1", id)
	}
	wage, expense, owed, bank := acct("5.1.01"), acct("5.1.02"), acct("2.1.10"), acct("1.1.02")
	journal := post("2024-12-31", entry(wage, dec("1000")), entry(expense, dec("40")), entry(owed, dec("-900")), entry(acct("2.1.20"), dec("-80")), entry(acct("2.1.13"), dec("-60")))
	payment := post("2025-01-05", entry(owed, dec("400")), entry(bank, dec("-400")))
	before := f.scalar("SELECT count(*)::text FROM transactions")
	row := "OLD,TK_0,1,1000,0,0,0,40,20,0,0,0,0,0,0,80,1000,100,900"
	form := url.Values{"_csrf": {"testcsrf"}, "date": {"2024-12-01"}, "journal": {journal}, "salary": {wage}, "insurance": {expense}, "register": {row}, "evidence": {strings.Repeat("a", 64)}, "mode": {"preview"}}
	f.send("POST", "/payroll/actual", form.Encode(), 409)
	for number, digest := range map[string]string{journal: strings.Repeat("a", 64), payment: strings.Repeat("b", 64)} {
		if _, err := f.db.Exec(ctx, `INSERT INTO documents(id_transaction,filename,original_filename,content_type,file_size,storage_path,checksum_sha256) SELECT id,'test','test','application/pdf',42,'synthetic',$2 FROM transactions WHERE transaction_number=$1`, number, digest); err != nil {
			t.Fatal(err)
		}
	}
	resp := f.send("POST", "/payroll/actual", form.Encode(), 303)
	if !strings.Contains(resp.Header().Get("Location"), "preview=1") || f.scalar("SELECT count(*)::text FROM payroll_runs WHERE payroll_period='2024-12'") != "0" {
		t.Fatal("preview", resp.Header().Get("Location"), f.scalar("SELECT string_agg(payroll_period,',') FROM payroll_runs"))
	}
	form.Set("mode", "commit")
	form.Set("register", row+"\n"+row)
	f.send("POST", "/payroll/actual", form.Encode(), 409)
	form.Set("register", strings.Replace(row, "80,1000,100,900", "81,1000,101,899", 1))
	f.send("POST", "/payroll/actual", form.Encode(), 409)
	form.Set("register", row)
	f.send("POST", "/payroll/actual", form.Encode(), 303)
	f.send("POST", "/payroll/actual", form.Encode(), 409)
	actual := f.scalar("SELECT id::text FROM payroll_runs WHERE payroll_period='2024-12'")
	pay := url.Values{"_csrf": {"testcsrf"}, "id": {actual}, "journal": {payment}, "bank": {bank}, "amount": {"400"}, "liability": {"PPH21"}, "evidence": {strings.Repeat("b", 64)}, "mode": {"commit"}}
	f.send("POST", "/payroll/settled", pay.Encode(), 409)
	pay.Set("liability", "NET_PAY")
	f.send("POST", "/payroll/settled", pay.Encode(), 303)
	f.send("POST", "/payroll/settled", pay.Encode(), 409)
	if before != f.scalar("SELECT count(*)::text FROM transactions") || f.scalar("SELECT count(*)::text FROM balaka_pay_sources") != "2" {
		t.Fatal("duplicate journal or missing evidence")
	}
	if err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return closeYear(ctx, tx, 2024, "wizard", false) }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.send("GET", "/payroll?period=2024-12", "", 200).Body.String(), "Rp 500") {
		t.Fatal("unpaid balance")
	}
	f.device()
	draft := f.json("POST", "/api/payroll", `{"payrollPeriod":"2024-01"}`, 201)["id"].(string)
	f.send("POST", "/api/payroll/"+draft+"/calculate", "{}", 400)
	f.send("DELETE", "/api/payroll/"+draft, "", 204)
	f.send("POST", "/api/payroll/"+run+"/calculate", "{}", 404)
	verify()
	report := f.send("GET", "/api/payroll/reconciliation/2024-12", "", 200).Body.String()
	if !strings.Contains(report, `"difference":0`) || !strings.Contains(report, `"remainingAtYearEnd":900`) || !strings.Contains(report, `"remainingNet":500`) {
		t.Fatal(report)
	}
}

func TestPayrollVersion(t *testing.T) {
	for period, want := range map[string]string{"2024-01": "", "2024-02": "", "2024-03": "2024-03", "2025-02": "2024-03", "2025-03": "2025-03", "2026-03": "2026-03", "2027-02": "2026-03", "2027-03": "", "bad": ""} {
		version, err := payrollVersion(period)
		if want == "" {
			if err != unsupportedPayroll {
				t.Errorf("unexpected support for %s", period)
			}
		} else if err != nil || version != "TER-2024/JP-"+want {
			t.Errorf("%s: %s %v", period, version, err)
		}
	}
}
