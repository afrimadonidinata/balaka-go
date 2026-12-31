package web

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const payrollHistorySchema = `
CREATE TABLE IF NOT EXISTS balaka_pay_profiles(
 employee uuid NOT NULL REFERENCES employees(id) ON DELETE CASCADE,
 effective date NOT NULL, ptkp text NOT NULL, risk integer NOT NULL CHECK(risk BETWEEN 1 AND 5),
 benefit numeric(19,2) NOT NULL CHECK(benefit>=0), actor text NOT NULL, recorded timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(employee,effective));
CREATE TABLE IF NOT EXISTS balaka_pay_sources(
 journal uuid PRIMARY KEY REFERENCES transactions(id),
 run uuid NOT NULL REFERENCES payroll_runs(id), kind text NOT NULL,
 evidence text NOT NULL UNIQUE, actor text NOT NULL, recorded timestamptz NOT NULL DEFAULT now())`

var unsupportedPayroll = errors.New("periode penggajian di luar cakupan")
var previewPayroll = errors.New("pratinjau penggajian")

// TER under PP 58/2023 and PMK 168/2023. Only complete BPJS windows
// with an explicit JP ceiling are supported for automatic payroll.
func payrollVersion(period string) (string, error) {
	_, from, err := jpLimit(period)
	if err != nil || period > "2027-02" {
		return "", unsupportedPayroll
	}
	return "TER-2024/JP-" + from, nil
}

// Recalculating additions retains the previously validated base, tax
// status, benefits and risk. Never source a later raise from the staff card.
const payrollPeople = `SELECT e.id,coalesce(CASE WHEN old.notes LIKE '% TER-2024/JP-%' THEN split_part(old.notes,' ',1) END,h.ptkp,e.ptkp_status) ptkp_status,
 coalesce(old.jkk_risk_class,h.risk)::text risk,coalesce(old.benefit_in_kind,h.benefit)::text benefit,
 coalesce(old.base_salary::text,(SELECT c.amount::text FROM employee_salary_components c
 JOIN salary_components s ON s.id=c.salary_component_id
 WHERE c.employee_id=e.id AND s.code='GAPOK' AND c.effective_date<=least(r.period_end,e.resign_date)
 AND (c.end_date IS NULL OR c.end_date>=greatest(r.period_start,e.hire_date))
 ORDER BY effective_date DESC,c.created_at DESC LIMIT 1)) base
 FROM employees e CROSS JOIN payroll_runs r
 LEFT JOIN payroll_details old ON old.id_payroll_run=r.id AND old.id_employee=e.id
 LEFT JOIN LATERAL (SELECT * FROM balaka_pay_profiles WHERE employee=e.id
 AND effective<=least(r.period_end,e.resign_date) ORDER BY effective DESC LIMIT 1) h ON true
 WHERE r.id=$1 AND (e.active OR e.resign_date IS NOT NULL)
 AND hire_date<=period_end AND (resign_date IS NULL OR resign_date>=period_start)`

var evidenceDigest = regexp.MustCompile("^[a-f0-9]{64}$")

// Only link an existing, unambiguous posted transaction. Never create a
// balancing journal or infer tax settlement from a payroll register.
func sourceJournal(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (string, string, error) {
	if !evidenceDigest.MatchString(value(a, "evidence")) {
		return "", "", invalid
	}
	var id, date string
	err := tx.QueryRow(ctx, `SELECT id::text,transaction_date::text FROM transactions t
 WHERE transaction_number=$1 AND status='POSTED' AND deleted_at IS NULL
 AND EXISTS(SELECT FROM documents d WHERE d.id_transaction=t.id AND d.deleted_at IS NULL AND d.checksum_sha256=$2)
 AND NOT EXISTS(SELECT FROM payroll_runs WHERE id_transaction=t.id)
 AND NOT EXISTS(SELECT FROM payroll_payments WHERE id_transaction=t.id)
 FOR UPDATE`, a["journal"], a["evidence"]).Scan(&id, &date)
	return id, date, err
}

func reconcilePayroll(ctx context.Context, tx pgx.Tx, id string, want map[string]decimal.Decimal) error {
	rows, err := list(ctx, tx, `SELECT c.account_code code,sum(j.debit_amount)::text dr,sum(j.credit_amount)::text cr
 FROM journal_entries j JOIN chart_of_accounts c ON c.id=j.id_account WHERE j.id_transaction=$1 GROUP BY c.account_code`, id)
	if err != nil {
		return err
	}
	for _, row := range rows {
		code := value(row, "code")
		amount, ok := want[code]
		if !ok || !decimal.Max(amount, decimal.Zero).Equal(dec(value(row, "dr"))) || !decimal.Max(amount.Neg(), decimal.Zero).Equal(dec(value(row, "cr"))) {
			return conflict
		}
		delete(want, code)
	}
	for _, v := range want {
		if !v.IsZero() {
			return conflict
		}
	}
	return nil
}

func saveSource(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	err := execute(`INSERT INTO balaka_pay_sources(journal,run,kind,evidence,actor) VALUES(@trx,@id,@kind,@evidence,@actor)`)(ctx, tx, a)
	if err == nil && a["mode"] == "preview" {
		return previewPayroll
	}
	return err
}

func recordPayrollPayment(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	id, date, err := sourceJournal(ctx, tx, a)
	if err != nil {
		return err
	}
	var bank string
	if err = tx.QueryRow(ctx, "SELECT account_code FROM chart_of_accounts WHERE id=$1 AND is_cash_bank", a["bank"]).Scan(&bank); err != nil {
		return err
	}
	amount := dec(value(a, "amount"))
	account := map[string]string{"NET_PAY": "2.1.10", "PPH21": "2.1.20", "BPJS": "2.1.13"}[value(a, "liability")]
	if err = reconcilePayroll(ctx, tx, id, map[string]decimal.Decimal{account: amount, bank: amount.Neg()}); err != nil {
		return err
	}
	a["date"], a["trx"], a["kind"] = date, id, a["liability"]
	if err = payLiability(ctx, tx, a); err != nil {
		return err
	}
	return saveSource(ctx, tx, a)
}

func recordActual(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	id, date, err := sourceJournal(ctx, tx, a)
	if err != nil {
		return err
	}
	period := value(a, "date")[:7]
	if date[:7] != period {
		return invalid
	}
	var run string
	err = tx.QueryRow(ctx, `INSERT INTO payroll_runs(payroll_period,period_start,period_end,notes)
 VALUES($1,$2::text::date,$2::text::date+interval '1 month - 1 day','ACTUAL') RETURNING id::text`, period, period+"-01").Scan(&run)
	if err != nil {
		return err
	}
	if err = readRegister(ctx, tx, run, value(a, "register")); err != nil {
		return err
	}
	if err = totalPayroll(ctx, tx, run); err != nil {
		return err
	}
	var gross, company, net, tax, bpjs, salary, insurance string
	err = tx.QueryRow(ctx, `SELECT total_gross::text,total_company_bpjs::text,total_net_pay::text,total_pph21::text,
 (total_company_bpjs+total_deductions-total_pph21)::text,s.account_code,b.account_code
 FROM payroll_runs r,chart_of_accounts s,chart_of_accounts b WHERE r.id=$1 AND s.id=$2 AND b.id=$3
 AND s.account_type='EXPENSE' AND b.account_type='EXPENSE' AND s.id<>b.id`, run, a["salary"], a["insurance"]).Scan(&gross, &company, &net, &tax, &bpjs, &salary, &insurance)
	if err != nil {
		return err
	}
	if err = reconcilePayroll(ctx, tx, id, map[string]decimal.Decimal{salary: dec(gross), insurance: dec(company), "2.1.10": dec(net).Neg(), "2.1.20": dec(tax).Neg(), "2.1.13": dec(bpjs).Neg()}); err != nil {
		return err
	}
	a["id"], a["trx"], a["kind"] = run, id, "ACTUAL"
	if err = execute("UPDATE payroll_runs SET status='POSTED',id_transaction=@trx,posted_at=now() WHERE id=@id")(ctx, tx, a); err != nil {
		return err
	}
	return saveSource(ctx, tx, a)
}

const registerColumns = "employee,ptkp,risk,base,bonus,thr,benefit,hc,he,jkk,jkm,tc,te,pc,pe,tax,gross,ded,net"

func readRegister(ctx context.Context, tx pgx.Tx, run, data string) error {
	reader := csv.NewReader(strings.NewReader(data))
	keys := strings.Split(registerColumns, ",")
	reader.FieldsPerRecord = len(keys)
	seen := map[string]bool{}
	for {
		row, err := reader.Read()
		if err == io.EOF && len(seen) > 0 {
			return nil
		}
		if err != nil || seen[row[0]] || !slices.Contains(strings.Split(employeePTKP, ","), row[1]) || len(row[2]) != 1 || !strings.Contains("12345", row[2]) {
			return invalid
		}
		seen[row[0]] = true
		args := pgx.NamedArgs{"run": run}
		for i, k := range keys {
			if i >= 3 && !money.MatchString(row[i]) {
				return invalid
			}
			args[k] = row[i]
		}
		err = execute(`INSERT INTO payroll_details(id_payroll_run,id_employee,notes,jkk_risk_class,base_salary,bonus,thr,benefit_in_kind,
 bpjs_kes_company,bpjs_kes_employee,bpjs_jkk,bpjs_jkm,bpjs_jht_company,bpjs_jht_employee,bpjs_jp_company,bpjs_jp_employee,pph21,gross_salary,total_deductions,net_pay)
 SELECT r.id,e.id,@ptkp,@risk,@base,@bonus,@thr,@benefit,@hc,@he,@jkk,@jkm,@tc,@te,@pc,@pe,@tax,@gross,@ded,@net
 FROM payroll_runs r,employees e WHERE r.id=@run AND e.employee_id=@employee AND e.hire_date<=r.period_end
 AND (e.resign_date IS NULL OR e.resign_date>=r.period_start)
 AND @gross::numeric=@base::numeric+@bonus::numeric+@thr::numeric
 AND @ded::numeric=@he::numeric+@te::numeric+@pe::numeric+@tax::numeric
 AND @net::numeric=@gross::numeric-@ded::numeric AND @gross::numeric>0`)(ctx, tx, args)
		if err != nil {
			return err
		}
	}
}
