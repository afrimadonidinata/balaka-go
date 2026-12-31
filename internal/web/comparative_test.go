package web

import (
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func checkComparative(t *testing.T, f *authFixture) {
	ctx := t.Context()
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	post := func(date, dr, cr, amount, ref string) {
		t.Helper()
		account := func(code string) string {
			return f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code)
		}
		a, b := account(dr), account(cr)
		err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
			id, e := book(ctx, tx, "wizard", date, ref, entry(a, dec(amount)), entry(b, dec(amount).Neg()))
			if e != nil {
				return e
			}
			_, e = tx.Exec(ctx, "UPDATE transactions SET reference_number=$2 WHERE id=$1", id, ref)
			return e
		})
		if err != nil {
			t.Fatal(ref, err)
		}
	}
	post("2023-12-31", "1.1.02", "3.1.01", "1000000", "opening")
	post("2024-01-10", "1.1.02", "4.1.02", "500000", "income")
	post("2024-02-10", "5.1.20", "1.1.02", "200000", "cost")
	post("2024-03-10", "1.2.01", "1.1.02", "100000", "asset")
	post("2024-04-10", "1.1.02", "3.1.01", "400000", "capital")
	post("2024-05-10", "3.2.01", "1.1.02", "50000", "distribution")
	post("2024-06-10", "1.1.01", "1.1.02", "150000", "transfer")
	const q = "?startDate=2024-01-01&endDate=2024-12-31&compareStart=2023-01-01&compareEnd=2023-12-31"
	check := func(v obj, expected map[string]float64) {
		t.Helper()
		for k, want := range expected {
			if v[k] != want {
				t.Fatalf("%s got %v want %v", k, v[k], want)
			}
		}
	}
	get := func(kind, query string) obj { return f.json("GET", "/reports/api/"+kind+query, "", 200) }
	verify := func() {
		t.Helper()
		cash := get("cash-flow", q)
		check(cash, map[string]float64{"beginningCashBalance": 1000000, "operatingReceipts": 500000, "operatingPayments": 200000, "operating": 300000, "investing": -100000, "financingReceipts": 400000, "financingPayments": 50000, "financing": 350000, "netCashFlow": 550000, "endingCashBalance": 1550000, "cashDifference": 0})
		if len(cash["sources"].([]any)) != 5 {
			t.Fatal("transfer included")
		}
		check(cash["comparison"].(map[string]any), map[string]float64{"endingCashBalance": 1000000})
		check(get("changes-in-equity", q), map[string]float64{"openingEquity": 1000000, "netIncome": 300000, "contributions": 400000, "distributions": -50000, "totalEquity": 1650000, "equityDifference": 0})
		check(get("balance-sheet", q), map[string]float64{"totalAssets": 1650000, "totalEquity": 1650000})
		check(get("income-statement", q), map[string]float64{"totalRevenue": 500000, "totalExpense": 200000, "netIncome": 300000})
	}
	verify()
	if err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return closeYear(ctx, tx, 2024, "wizard", false) }); err != nil {
		t.Fatal(err)
	}
	verify()
	if f.scalar("SELECT sum(j.debit_amount-j.credit_amount)::text"+postedSQL+" AND a.is_cash_bank AND transaction_date<='2024-12-31'") != "1550000.00" {
		t.Fatal("ledger")
	}
	post("2025-01-01", "1.1.10", "4.1.02", "100.25", "accrued")
	post("2025-01-02", "5.1.20", "2.1.01", "150.50", "unpaid")
	post("2025-01-03", "1.1.10", "3.2.01", "10.75", "PPA-1")
	const next = "?startDate=2025-01-01&endDate=2025-12-31&compareStart=2024-01-01&compareEnd=2024-12-31"
	check(get("changes-in-equity", next), map[string]float64{"openingEquity": 1650000, "priorAdjustments": 10.75, "netIncome": -50.25, "totalEquity": 1649960.50, "equityDifference": 0, "netCashFlow": 0})
	for kind, label := range map[string]string{"cash-flow": "Saldo akhir kas", "changes-in-equity": "Ekuitas akhir", "balance-sheet": "Total Aset", "income-statement": "Laba/rugi bersih"} {
		path := "/reports/" + kind
		printed := f.send("GET", path+"/print"+next, "", 200).Body.String()
		if !strings.Contains(printed, label) || !strings.Contains(printed, "Pembanding 2024-01-01") {
			t.Fatal(kind, label)
		}
		file, e := excelize.OpenReader(f.send("GET", path+"/export/excel"+next, "", 200).Body)
		if e != nil {
			t.Fatal(e)
		}
		rows, e := file.GetRows("Sheet1")
		file.Close()
		if e != nil || len(rows) < 3 || len(rows[1]) != 3 {
			t.Fatal(rows, e)
		}
		found := false
		for _, row := range rows {
			if row[0] == label && len(row) == 3 {
				want := map[string]string{"cash-flow": "1.550.000", "income-statement": "300.000", "balance-sheet": "1.650.000", "changes-in-equity": "1.650.000"}[kind]
				found = row[2] == want && strings.Contains(printed, want)
			}
		}
		if !found {
			t.Fatal(kind, rows)
		}
	}
	f.send("GET", "/reports/cash-flow?compareStart=2023-01-01", "", 400)
	post("2026-02-01", "1.1.02", "2.1.01", "20.10", "unclear")
	v := get("cash-flow", "?startDate=2026-01-01&endDate=2026-12-31")
	check(v, map[string]float64{"cashDifference": 20.10, "unclassifiedReceipts": 20.10})
	if len(v["warnings"].([]any)) == 0 {
		t.Fatal("no warning")
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		srv := httptest.NewServer(f.h)
		defer srv.Close()
		if out, e := exec.CommandContext(ctx, "node", "../../browser/comparative.mjs", srv.URL).CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
	}
	const prefs = "_csrf=testcsrf&locale=en-US&group=%2C&point=.&places=2&negative=leading&currency=after&zero=dash&red=on"
	f.send("POST", "/settings/regional", strings.Replace(prefs, "point=.", "point=%2C", 1), 400)
	f.send("POST", "/settings/regional", strings.Replace(prefs, "places=2", "places=9", 1), 400)
	f.send("POST", "/settings/regional", prefs, 303)
	runSQL := func(sql string) {
		t.Helper()
		if _, err := f.db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	runSQL("ALTER TABLE balaka_regional ADD CONSTRAINT reject_change CHECK (settings->>'Places' = '2')")
	f.send("POST", "/settings/regional", strings.Replace(prefs, "places=2", "places=3", 1), 500)
	if got := f.scalar("SELECT settings->>'Places' FROM balaka_regional"); got != "2" {
		t.Fatal("preference changed after failed save", got)
	}
	runSQL("ALTER TABLE balaka_regional DROP CONSTRAINT reject_change")
	runSQL("ALTER TABLE balaka_regional RENAME COLUMN settings TO unavailable")
	f.send("GET", "/settings/regional", "", 500)
	runSQL("ALTER TABLE balaka_regional RENAME COLUMN unavailable TO settings")
	runSQL(`UPDATE balaka_regional SET settings='{"Places":"bad","Locale":"en-US"}'`)
	if !strings.Contains(f.send("GET", "/settings/regional", "", 200).Body.String(), `data-locale="id-ID"`) {
		t.Fatal("expected default locale")
	}
	f.send("POST", "/settings/regional", prefs, 303)
	// The saved preference applies to exports without altering numeric API values.
	check(get("cash-flow", q), map[string]float64{"endingCashBalance": 1550000, "netCashFlow": 550000})
	x, e := excelize.OpenReader(f.send("GET", "/reports/cash-flow/export/excel"+q, "", 200).Body)
	if e != nil {
		t.Fatal(e)
	}
	defer x.Close()
	values, e := x.GetRows("Sheet1")
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range values {
		if len(row) == 3 && row[0] == "Saldo akhir kas" && row[1] == "1,550,000.00" && row[2] == "1,000,000.00" {
			return
		}
	}
	t.Fatal(values)

}
