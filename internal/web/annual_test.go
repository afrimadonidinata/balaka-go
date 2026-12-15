package web

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func demoRows(t *testing.T, pack, file string) [][]string {
	t.Helper()
	f, e := os.Open("testdata/annual/" + pack + "/" + file + ".csv")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comment = '#'
	r.FieldsPerRecord = -1 // Java notes sometimes contain unquoted commas.
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	return rows[1:]
}

type demoLedger struct {
	t      *testing.T
	ctx    context.Context
	tx     pgx.Tx
	pack   string
	slots  map[string]string
	assets []string
}

func (d *demoLedger) check(err error, label string) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(d.pack, label, err)
	}
}
func (d *demoLedger) post(date, name, amount, inputs, description, reference, project string) {
	if name == "__ASSET__" {
		v := strings.Split(inputs, "|")
		if len(v) != 7 || v[6] != "STRAIGHT_LINE" {
			d.t.Fatal(inputs)
		}
		var category, id string
		d.check(d.tx.QueryRow(d.ctx, "SELECT id::text FROM asset_categories WHERE code=$1", v[2]).Scan(&category), inputs)
		d.check(buyAsset(d.ctx, d.tx, pgx.NamedArgs{"actor": "wizard", "date": date, "bank": d.slots["BANK"], "category": category, "code": v[0], "name": v[1], "amount": v[3], "residual": v[5]}), inputs)
		d.check(d.tx.QueryRow(d.ctx, "UPDATE fixed_assets SET useful_life_months=$1::text::int WHERE asset_code=$2 RETURNING id::text", v[4], v[0]).Scan(&id), inputs)
		d.assets = append(d.assets, id)
		return
	}
	in := posting{TransactionDate: date, Description: description, Amount: json.Number(amount), AccountSlots: d.slots, Variables: map[string]json.Number{}}
	if inputs != "" {
		for _, input := range strings.Split(inputs, "|") {
			key, val, ok := strings.Cut(input, ":")
			if !ok || !strings.HasPrefix(key, "var_") {
				d.t.Fatal(input)
			}
			in.Variables[strings.TrimPrefix(key, "var_")] = json.Number(val)
			if key == "var_grossSales" || key == "var_revenueAmount" {
				in.Amount = json.Number(val)
			}
		}
	}
	d.check(d.tx.QueryRow(d.ctx, "SELECT id::text FROM journal_templates WHERE template_name=$1 AND active AND is_current_version", name).Scan(&in.TemplateID), name)
	id, e := createJournal(d.ctx, d.tx, in, "wizard", "", false)
	d.check(e, name)
	_, e = d.tx.Exec(d.ctx, "UPDATE transactions SET reference_number=nullif($1,''),id_project=(SELECT id FROM projects WHERE code=$2) WHERE id=$3", reference, project, id)
	d.check(e, reference)
	d.check(postJournal(d.ctx, d.tx, id, "wizard"), name)
}

func (d *demoLedger) month(end time.Time) {
	salary := map[string]string{"campus": "8000000", "coffee-shop": "5000000", "online-seller": "5500000", "it-service": "15000000"}
	risk := "1"
	if d.pack == "coffee-shop" {
		risk = "2"
	}
	date := end.Format(time.DateOnly)
	a := pgx.NamedArgs{"actor": "wizard", "date": date, "fallback": salary[d.pack], "risk": risk}
	d.check(calculateRun(d.ctx, d.tx, a), "calculate "+date)
	var id, net, bpjs, tax string
	d.check(d.tx.QueryRow(d.ctx, `UPDATE payroll_runs SET status='APPROVED' WHERE payroll_period=$1 AND status='CALCULATED' RETURNING id::text,total_net_pay::text,(total_company_bpjs+total_deductions-total_pph21)::text,total_pph21::text`, date[:7]).Scan(&id, &net, &bpjs, &tax), date)
	a["id"] = id
	d.check(postPayroll(d.ctx, d.tx, a), "post payroll "+date)
	d.post(date, "Bayar Hutang Gaji", net, "", "Gaji "+date, "GAJI-"+date[:7], "")
	d.post(date, "Bayar Hutang BPJS", bpjs, "", "BPJS "+date, "BPJS-"+date[:7], "")
	if dec(tax).IsPositive() {
		d.post(end.AddDate(0, 0, 10).Format(time.DateOnly), "Setor PPh 21", tax, "", "PPh21 "+date, "PPH21-"+date[:7], "")
	}
	if d.pack == "it-service" && end.Month() > 1 {
		var vat string
		d.check(d.tx.QueryRow(d.ctx, `SELECT coalesce(sum(j.credit_amount-j.debit_amount),0)::text FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN chart_of_accounts c ON c.id=j.id_account WHERE c.account_code='2.1.03' AND t.transaction_date>=make_date(2025,$1,1)-interval '1 month' AND t.transaction_date<make_date(2025,$1,1)`, int(end.Month())).Scan(&vat), "PPN")
		if dec(vat).IsPositive() {
			d.post(date[:8]+"15", "Setor PPN", vat, "", "PPN "+date, "PPN-"+date[:7], "")
		}
	}
	for _, asset := range d.assets {
		d.check(depreciate(d.ctx, d.tx, pgx.NamedArgs{"actor": "wizard", "id": asset}), "depreciate "+date)
	}
}

// seedAnnual leaves the books open for pre-closing checks and staging backups.
func seedAnnual(t *testing.T, db *pgxpool.Pool, cfg Config, pack string) http.Handler {
	t.Helper()
	ctx := t.Context()
	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, pack) != 303 {
		t.Fatal(pack)
	}
	tx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	d := demoLedger{t: t, tx: tx, ctx: ctx, pack: pack, slots: map[string]string{}}
	for hint, code := range map[string]string{"BANK": "1.1.02", "Bank Tujuan": "1.1.02", "Bank Asal": "1.1.01", "PENDAPATAN": "4.1.01"} {
		if hint == "PENDAPATAN" && pack != "it-service" || strings.HasPrefix(hint, "Bank ") && pack != "coffee-shop" {
			continue
		}
		var id string
		d.check(tx.QueryRow(ctx, "SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code).Scan(&id), hint)
		d.slots[hint] = id
	}
	for _, r := range demoRows(t, pack, "staff") {
		_, e = tx.Exec(ctx, "INSERT INTO employees(employee_id,name,ptkp_status,hire_date) VALUES($1,$1,$2,$3::text::date)", r[0], r[1], r[2])
		d.check(e, r[0])
	}
	rows := demoRows(t, pack, "demo-transactions")
	if pack == "online-seller" {
		ids := map[string]string{}
		for _, i := range demoRows(t, pack, "expected-inventory") {
			var id string
			d.check(tx.QueryRow(ctx, "INSERT INTO products(code,name,unit,costing_method,track_inventory) VALUES($1,$2,'pcs',$3,true) RETURNING id::text", i[0], i[1], i[4]).Scan(&id), i[0])
			ids[i[0]] = id
		}
		for _, r := range demoRows(t, pack, "transactions") {
			qty := dec(r[4])
			want := qty.Mul(dec(r[5]))
			cost := want
			if r[2] == "SALE" {
				cost = dec("0")
			}
			got, err := stock(ctx, tx, ids[r[3]], r[2], qty, cost, pgx.NamedArgs{"actor": "wizard", "date": r[1], "ref": r[7]})
			d.check(err, r[7])
			if !got.Equal(want) {
				t.Fatal(r[7], got, want)
			}
		}
	}
	counts := map[string]int{"campus": 126, "coffee-shop": 126, "online-seller": 162, "it-service": 80}
	if len(rows) != counts[pack] {
		t.Fatal(len(rows))
	}
	for m := time.January; m <= time.December; m++ {
		end := time.Date(2025, m+1, 0, 0, 0, 0, 0, time.UTC)
		for len(rows) > 0 && strings.HasPrefix(rows[0][0], end.Format("2006-01")) {
			r := rows[0]
			rows = rows[1:]
			if len(r) != 8 || r[7] != "POST" {
				t.Fatal(r)
			}
			if r[6] != "" {
				_, e = tx.Exec(ctx, "INSERT INTO projects(code,name) VALUES($1,$1) ON CONFLICT DO NOTHING", r[6])
				d.check(e, r[6])
			}
			d.post(r[0], r[1], r[2], r[3], r[4], r[5], r[6])
		}
		d.month(end)
	}
	if len(rows) > 0 {
		t.Fatal(rows[0])
	}
	d.check(tx.Commit(ctx), "commit")
	return h
}

func annualDemo(t *testing.T, db *pgxpool.Pool, cfg Config, pack string) {
	ctx := t.Context()
	h := seedAnnual(t, db, cfg, pack)
	d := demoLedger{t: t, pack: pack}
	s := Server{db: db}
	for month := time.January; month <= time.December; month++ {
		end := time.Date(2025, month+1, 0, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		report, err := s.statement(ctx, "balance-sheet", "2025-01-01", end)
		d.check(err, end)
		v := report.API
		if v["totalAssets"] != v["totalLiabilitiesEquity"] || v["totalDebit"] != v["totalCredit"] || !dec(fmt.Sprint(v["totalDebit"])).IsPositive() {
			t.Fatal("imbalance", end)
		}
	}
	var ok bool
	d.check(db.QueryRow(ctx, "SELECT count(*)=12 AND bool_and(status='POSTED' AND total_net_pay=total_gross-total_deductions) FROM payroll_runs WHERE payroll_period LIKE '2025-%'").Scan(&ok), "payroll")
	if !ok {
		t.Fatal("payroll reconciliation")
	}
	var inventory [][]string
	if pack == "coffee-shop" || pack == "online-seller" {
		inventory = demoRows(t, pack, "expected-inventory")
		if len(inventory) != map[string]int{"coffee-shop": 12, "online-seller": 4}[pack] {
			t.Fatal("inventory rows")
		}
		for _, i := range inventory {
			d.check(db.QueryRow(ctx, "SELECT quantity=$2::text::numeric AND average_cost=$3::text::numeric AND total_cost=quantity*average_cost FROM inventory_balances b JOIN products p ON p.id=b.id_product WHERE code=$1", i[0], i[2], i[3]).Scan(&ok), i[0])
			if !ok {
				t.Fatal(i)
			}
		}
	}
	if pack == "coffee-shop" {
		for _, o := range demoRows(t, pack, "production-orders") {
			d.check(db.QueryRow(ctx, `SELECT b.code=$2 AND quantity=$3::text::numeric AND order_date=$4::text::date AND planned_completion_date=$5::text::date AND o.notes=$6 AND status='COMPLETED' AND unit_cost*quantity=total_component_cost FROM production_orders o JOIN bill_of_materials b ON b.id=o.id_bill_of_material WHERE order_number=$1`, "PROD-00"+o[0], o[1], o[2], o[3], o[4], o[5]).Scan(&ok), o[1])
			if !ok {
				t.Fatal(o)
			}
		}
	}
	r, e := s.statement(ctx, "trial-balance", "2025-01-01", "2025-12-31")
	d.check(e, "trial")
	balances := map[string]string{}
	for _, i := range r.API["items"].([]obj) {
		balances[i["account"].(obj)["accountCode"].(string)] = dec(fmt.Sprint(i["debitBalance"])).Sub(dec(fmt.Sprint(i["creditBalance"]))).String()
	}
	expected := demoRows(t, pack, "expected-balances")
	if len(expected) != map[string]int{"it-service": 18, "campus": 25, "coffee-shop": 23, "online-seller": 24}[pack] {
		t.Fatal("balance count", len(expected))
	}
	for _, row := range expected {
		if len(row) < 4 || balances[row[0]] == "" || !money.MatchString(row[3]) || (row[2] != "CREDIT" && row[2] != "DEBIT") {
			t.Fatal("invalid or missing account", row)
		}
		want := dec(row[3])
		if row[2] == "CREDIT" {
			want = want.Neg()
		}
		if dec(balances[row[0]]).Sub(want).Abs().GreaterThan(dec("1")) {
			t.Errorf("%s got %s want %s", row[0], balances[row[0]], want)
		}
		delete(balances, row[0])
	}
	if len(balances) > 0 {
		t.Error(balances)
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		stock, err := json.Marshal(inventory)
		d.check(err, "stock")
		srv := httptest.NewServer(h)
		defer srv.Close()
		if out, err := exec.CommandContext(ctx, "node", "../../browser/annual.mjs", srv.URL, pack, string(stock)).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	d.check(pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return closeYear(ctx, tx, 2025, "wizard", false) }), "closing")
	after, err := s.statement(ctx, "balance-sheet", "2025-01-01", "2025-12-31")
	d.check(err, "closed")
	retained := "3.2.01"
	if pack == "coffee-shop" {
		retained = "3.2.02"
	}
	var transferred string
	d.check(db.QueryRow(ctx, `SELECT sum(j.credit_amount-j.debit_amount)::text FROM journal_entries j JOIN transactions t ON j.id_transaction=t.id JOIN chart_of_accounts a ON a.id=j.id_account WHERE t.closing_entry AND a.account_code=$1 AND t.status='POSTED'`, retained).Scan(&transferred), "retained earnings")
	if !dec(transferred).Equal(dec(fmt.Sprint(r.API["netIncome"]))) {
		t.Fatal("incorrect retained earnings", transferred)
	}
	if after.API["totalAssets"] != r.API["totalAssets"] || after.API["totalEquity"] != r.API["totalEquity"] || after.API["currentYearEarnings"] != json.Number("0.00") {
		t.Fatal("closing changed balances", after.API["currentYearEarnings"])
	}
}
