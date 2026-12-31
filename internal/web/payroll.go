package web

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"time"
)

const employeePTKP = "TK_0,TK_1,TK_2,TK_3,K_0,K_1,K_2,K_3,K_I_0,K_I_1,K_I_2,K_I_3"

const sourceFields = " journal:Nomor_transaksi evidence:SHA-256_bukti_sumber mode:Tindakan:preview,commit"
const riskField = " risk:Risiko_JKK:1,2,3,4,5"

func init() {
	choices["login"] = "SELECT id,username label FROM users WHERE active AND deleted_at IS NULL"
	choices["salaryStaff"] = "SELECT id,employee_id||' · '||name label FROM employees WHERE active OR resign_date IS NOT NULL ORDER BY name,employee_id"
	choices["staff"] = "SELECT id,employee_id label FROM employees WHERE active OR resign_date IS NOT NULL"
	choices["historicalStaff"] = "SELECT id,employee_id label FROM employees ORDER BY employee_id"
	choices["expense"] = "SELECT id,account_code||' · '||account_name label FROM chart_of_accounts WHERE account_type='EXPENSE' AND NOT is_header ORDER BY account_code"
	choices["postedRun"] = "SELECT id,payroll_period label FROM payroll_runs WHERE status='POSTED' ORDER BY payroll_period DESC"
	choices["run"] = "SELECT id,payroll_period label FROM payroll_runs WHERE status<>'CANCELLED'"
	operations = append(operations, operation{"employees", "Karyawan", "EMPLOYEE_VIEW", `SELECT id,employee_id,name,ptkp_status,to_char(hire_date,'DD-MM-YYYY') AS started
 FROM employees WHERE active AND (@ptkp::text='' OR ptkp_status=@ptkp)
 AND (@search::text='' OR strpos(lower(employee_id),lower(@search))>0 OR strpos(lower(name),lower(@search))>0)
 ORDER BY name,employee_id`, []action{
		{"new", "Tambah karyawan", "EMPLOYEE_CREATE", "code:ID_karyawan name:Nama_lengkap date:Tanggal_masuk:date email:Email:email? login:Akun_pengguna:login? ptkp:Status_PTKP:" + employeePTKP, execute("INSERT INTO employees(employee_id,name,hire_date,email,id_user,ptkp_status) VALUES(@code,@name,@date::date,nullif(@email,''),nullif(@login,'')::uuid,@ptkp)")},
		{"salary", "Gaji pokok", "SALARY_COMPONENT_MANAGE", "id:Karyawan:salaryStaff amount:Gaji_pokok_(Rp):positive date:Berlaku_mulai:date", execute("INSERT INTO employee_salary_components(employee_id,salary_component_id,amount,effective_date) SELECT @id::uuid,id,@amount::numeric,@date::date FROM salary_components WHERE code='GAPOK'")},
	}}, operation{"payroll", "Penggajian", "PAYROLL_VIEW", `SELECT r.id,payroll_period AS period,status,employee_count AS employees,coalesce(r.notes='ACTUAL',false) actual,
 total_gross::text AS gross,total_pph21::text AS tax,total_net_pay::text AS net,
 (total_net_pay-coalesce((SELECT sum(amount) FROM payroll_payments WHERE id_payroll_run=r.id AND liability='NET_PAY'),0))::text AS remaining
 FROM payroll_runs r WHERE (@period::text='' OR payroll_period=@period)
 AND (@status::text='' OR status=@status) ORDER BY payroll_period DESC`, []action{
		{"resign", "Catat akhir masa kerja", "EMPLOYEE_EDIT PAYROLL_CREATE", "id:Karyawan:historicalStaff date:Tanggal_terakhir_bekerja:date", execute(`UPDATE employees SET resign_date=@date::date,active=false,updated_at=now() WHERE id=@id AND @date::date<current_date AND resign_date IS NULL AND @date::date>=hire_date AND NOT EXISTS(SELECT FROM payroll_details d JOIN payroll_runs r ON r.id=d.id_payroll_run WHERE d.id_employee=@id AND r.status='POSTED' AND r.period_start>@date::date)`)},
		{"profile", "Simpan profil", "EMPLOYEE_EDIT PAYROLL_CREATE", "id:Karyawan:historicalStaff date:Berlaku_mulai:date ptkp:PTKP:" + employeePTKP + riskField + " benefit:Natura_bulanan:money", execute(`INSERT INTO balaka_pay_profiles(employee,effective,ptkp,risk,benefit,actor) SELECT id,@date::date,@ptkp,@risk::int,@benefit::numeric,@actor FROM employees WHERE id=@id AND @date::date>=hire_date AND (resign_date IS NULL OR @date::date<=resign_date)`)},
		{"actual", "Periksa atau tautkan register", "PAYROLL_CREATE PAYROLL_APPROVE PAYROLL_POST", "date:Tanggal_periode:date salary:Beban_gaji:expense insurance:Beban_BPJS:expense register:Register_CSV:csv" + sourceFields, recordActual},
		{"settled", "Periksa atau tautkan pembayaran", "PAYROLL_POST", "id:Periode:postedRun liability:Kewajiban:NET_PAY,BPJS,PPH21 amount:Jumlah:positive bank:Bank:bank" + sourceFields, recordPayrollPayment},
		{"calculate", "Hitung gaji", "PAYROLL_CREATE", "date:Tanggal_periode:date" + riskField + " id:Penerima_tambahan:staff? bonus:Bonus:money thr:THR:money benefit:Natura:money", calculateRun},
		{"schedule", "Jadwalkan gaji", "PAYROLL_CREATE", "day:Tanggal_1–28:positive amount:Gaji_cadangan:positive" + riskField + " active:Aktif:true,false", execute(`INSERT INTO payroll_schedule(day_of_month,base_salary,jkk_risk_class,active) SELECT @day::int,@amount::numeric,@risk::int,@active::boolean WHERE NOT EXISTS(SELECT FROM payroll_schedule)`)},
		{"approve", "Setujui", "PAYROLL_APPROVE", "id:Periode:run", execute("UPDATE payroll_runs SET status='APPROVED' WHERE id=@id::uuid AND status='CALCULATED'")},
		{"post", "Posting gaji", "PAYROLL_POST", "id:Periode:run", postPayroll},
		{"pay", "Bayar kewajiban", "PAYROLL_POST", "id:Periode:run liability:Kewajiban:NET_PAY,BPJS,PPH21 amount:Jumlah:positive bank:Bank:bank date:Tanggal:date", payLiability},
	}})
}
func calculateRun(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	date, e := time.Parse(time.DateOnly, value(a, "date"))
	if e != nil || date.Year() < 1 {
		return invalid
	}
	period := date.Format("2006-01")
	version, err := payrollVersion(period)
	if err != nil {
		return err
	}
	run := value(a, "existing")
	if run == "" {
		if e = tx.QueryRow(ctx, "INSERT INTO payroll_runs(payroll_period,period_start,period_end) VALUES($1,$2::text::date,$2::text::date+interval '1 month - 1 day') RETURNING id::text", period, period+"-01").Scan(&run); e != nil {
			return e
		}
	}
	people, e := list(ctx, tx, payrollPeople, run)
	if e != nil || len(people) == 0 {
		return invalid
	}
	if a["existing"] != nil {
		if _, e = tx.Exec(ctx, "DELETE FROM payroll_details WHERE id_payroll_run=$1", run); e != nil {
			return e
		}
	}
	applied := dec(value(a, "bonus")).Add(dec(value(a, "thr"))).Add(dec(value(a, "benefit"))).IsZero()
	for _, p := range people {
		base := dec(value(p, "base"))
		if base.IsZero() {
			base = dec(value(a, "fallback"))
		}
		if !base.IsPositive() {
			return invalid
		}
		bonus, thr, benefit := decimal.Zero, decimal.Zero, decimal.Zero
		if a["existing"] != nil {
			var b, h string
			if e = tx.QueryRow(ctx, `SELECT coalesce(sum(amount) FILTER(WHERE addition_type='BONUS'),0)::text,coalesce(sum(amount) FILTER(WHERE addition_type='THR'),0)::text FROM payroll_additions WHERE id_payroll_run=$1 AND id_employee=$2`, run, p["id"]).Scan(&b, &h); e != nil {
				return e
			}
			bonus, thr = dec(b), dec(h)
		} else if p["id"] == a["id"] {
			bonus = dec(value(a, "bonus"))
			thr = dec(value(a, "thr"))
			benefit = dec(value(a, "benefit"))
			applied = true
		}
		gross := base.Add(bonus).Add(thr)
		risk := value(p, "risk")
		if risk == "" {
			risk = value(a, "risk")
		} else {
			benefit = benefit.Add(dec(value(p, "benefit")))
		}
		c, err := contributions(&base, period, risk)
		if err != nil {
			return invalid
		}
		income := gross.Add(benefit)
		status := value(p, "ptkp_status")
		var tax decimal.Decimal
		if date.Month() == 12 {
			var prior, pension, paid string
			if e = tx.QueryRow(ctx, `SELECT coalesce(sum(gross_salary+benefit_in_kind),0)::text,coalesce(sum(bpjs_jht_employee+bpjs_jp_employee),0)::text,coalesce(sum(pph21),0)::text FROM payroll_details d JOIN payroll_runs r ON r.id=d.id_payroll_run WHERE id_employee=$1 AND status='POSTED' AND left(payroll_period,4)=$2 AND right(payroll_period,2)<>'12'`, p["id"], period[:4]).Scan(&prior, &pension, &paid); e != nil {
				return e
			}
			_, tax, err = decemberTax([]decimal.Decimal{dec(prior), income}, dec(pension).Add(c["te"]).Add(c["pe"]), status, dec(paid))
			if err != nil {
				return invalid
			}
		} else {
			monthly, err := monthlyTax(&income, status)
			if err != nil {
				return invalid
			}
			tax = monthly.tax
		}
		ded := tax.Add(c.employee())
		if ded.GreaterThan(gross) {
			return invalid
		}
		args := pgx.NamedArgs{"run": run, "staff": p["id"], "base": base.String(), "gross": gross.String(), "bonus": bonus.String(), "thr": thr.String(), "benefit": benefit.String(), "tax": tax.String(), "ded": ded.String(), "risk": risk, "snapshot": status + " " + version}
		for k, v := range c {
			args[k] = v.String()
		}
		if e = execute(`INSERT INTO payroll_details(id_payroll_run,id_employee,base_salary,gross_salary,bonus,thr,benefit_in_kind,bpjs_kes_company,bpjs_kes_employee,bpjs_jkk,bpjs_jkm,bpjs_jht_company,bpjs_jht_employee,bpjs_jp_company,bpjs_jp_employee,pph21,total_deductions,net_pay,jkk_risk_class,notes) VALUES(@run,@staff,@base,@gross,@bonus,@thr,@benefit,@hc,@he,@jkk,@jkm,@tc,@te,@pc,@pe,@tax,@ded,@gross::numeric-@ded::numeric,@risk,@snapshot)`)(ctx, tx, args); e != nil {
			return e
		}
		for k, v := range map[string]decimal.Decimal{"THR": thr, "BONUS": bonus} {
			if a["existing"] == nil && v.IsPositive() {
				if _, e = tx.Exec(ctx, "INSERT INTO payroll_additions(id,id_payroll_run,id_employee,addition_type,amount) VALUES(gen_random_uuid(),$1,$2,$3,$4::text::numeric)", run, p["id"], k, v.String()); e != nil {
					return e
				}
			}
		}
	}
	if !applied {
		return invalid
	}
	return totalPayroll(ctx, tx, run)
}
func totalPayroll(ctx context.Context, tx pgx.Tx, run string) error {
	_, e := tx.Exec(ctx, `UPDATE payroll_runs SET status='CALCULATED',(total_gross,total_deductions,total_net_pay,total_company_bpjs,total_pph21,employee_count)=(SELECT sum(gross_salary),sum(total_deductions),sum(net_pay),sum(bpjs_kes_company+bpjs_jkk+bpjs_jkm+bpjs_jht_company+bpjs_jp_company),sum(pph21),count(*) FROM payroll_details WHERE id_payroll_run=$1) WHERE id=$1`, run)
	return e
}
func postPayroll(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var in posting
	var gross, company, bpjs, net, tax, bonus, thr string
	e := tx.QueryRow(ctx, `SELECT r.period_end::text,r.total_gross::text,r.total_company_bpjs::text,(r.total_company_bpjs+r.total_deductions-r.total_pph21)::text,r.total_net_pay::text,r.total_pph21::text,(SELECT sum(bonus)::text FROM payroll_details WHERE id_payroll_run=r.id),(SELECT sum(thr)::text FROM payroll_details WHERE id_payroll_run=r.id),(SELECT id::text FROM journal_templates WHERE template_name='Post Gaji Bulanan' AND active AND is_current_version LIMIT 1) FROM payroll_runs r WHERE id=$1 AND status='APPROVED' FOR UPDATE`, a["id"]).Scan(&in.TransactionDate, &gross, &company, &bpjs, &net, &tax, &bonus, &thr, &in.TemplateID)
	if e != nil {
		return e
	}
	var health string
	if err := tx.QueryRow(ctx, "SELECT sum(bpjs_kes_company)::text FROM payroll_details WHERE id_payroll_run=$1", a["id"]).Scan(&health); err != nil {
		return err
	}
	in.Description = "Gaji " + in.TransactionDate[:7]
	in.Amount = json.Number(gross)
	in.Variables = map[string]json.Number{"grossSalary": json.Number(dec(gross).Sub(dec(bonus)).Sub(dec(thr)).String()), "companyBpjs": json.Number(company), "totalBpjs": json.Number(bpjs), "netPay": json.Number(net), "bonus": json.Number(dec(bonus).String()), "thr": json.Number(dec(thr).String()), "pph21": json.Number(decimal.Max(dec(tax), decimal.Zero).String()), "pph21Overpaid": json.Number(decimal.Max(dec(tax).Neg(), decimal.Zero).String())}
	in.Variables["companyBpjsKes"] = json.Number(health)
	in.Variables["companyBpjsTk"] = json.Number(dec(company).Sub(dec(health)).String())
	for k, v := range in.Variables {
		in.Variables[k] = json.Number(dec(v.String()).String())
	}
	id, _, e := createOnce(ctx, tx, in, value(a, "actor"), "payroll:"+value(a, "id"), false)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "UPDATE payroll_runs SET status='POSTED',id_transaction=$1,posted_at=now() WHERE id=$2", id, a["id"])
	return e
}
func payLiability(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var total, paid, account string
	e := tx.QueryRow(ctx, `SELECT (CASE $2::text WHEN 'NET_PAY' THEN total_net_pay WHEN 'PPH21' THEN total_pph21 ELSE total_company_bpjs+total_deductions-total_pph21 END)::text,(SELECT id::text FROM chart_of_accounts WHERE account_code=CASE $2::text WHEN 'NET_PAY' THEN '2.1.10' WHEN 'PPH21' THEN '2.1.20' ELSE '2.1.13' END) FROM payroll_runs WHERE id=$1 AND status='POSTED' AND period_start<=$3::text::date FOR UPDATE`, a["id"], a["liability"], a["date"]).Scan(&total, &account)
	if e != nil {
		return e
	}
	if e = tx.QueryRow(ctx, "SELECT coalesce(sum(amount),0)::text FROM payroll_payments WHERE id_payroll_run=$1 AND liability=$2", a["id"], a["liability"]).Scan(&paid); e != nil {
		return e
	}
	amount := dec(value(a, "amount"))
	if amount.Add(dec(paid)).GreaterThan(dec(total)) {
		return conflict
	}
	if a["trx"] == nil {
		id, e := book(ctx, tx, value(a, "actor"), value(a, "date"), "Payroll "+value(a, "liability"), entry(account, amount), entry(value(a, "bank"), amount.Neg()))
		if e != nil {
			return e
		}
		a["trx"] = id
	}
	return execute("INSERT INTO payroll_payments(id_payroll_run,liability,kind,payment_date,amount,fee_amount,id_bank_account,id_transaction,created_at,created_by) VALUES(@id,@liability,'PAYMENT',@date,@amount,0,@bank,@trx,now(),@actor)")(ctx, tx, a)
}
func RunPayroll(ctx context.Context, db *pgxpool.Pool, day time.Time) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var fallback, risk string
		e := tx.QueryRow(ctx, "SELECT base_salary::text,jkk_risk_class::text FROM payroll_schedule WHERE active AND auto_calculate AND day_of_month<=$1 AND NOT EXISTS(SELECT FROM payroll_runs WHERE payroll_period=$2) LIMIT 1 FOR UPDATE SKIP LOCKED", day.Day(), day.Format("2006-01")).Scan(&fallback, &risk)
		if e == pgx.ErrNoRows {
			return nil
		}
		if e != nil {
			return e
		}
		return calculateRun(ctx, tx, pgx.NamedArgs{"date": day.Format(time.DateOnly), "risk": risk, "fallback": fallback})
	})
}
