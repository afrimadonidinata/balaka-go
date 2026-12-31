package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"
)

func init() {
	const scope = "payroll:write"
	const manage = "SALARY_COMPONENT_MANAGE"
	registerEndpoint("PUT /api/employees/{id}", scope, "EMPLOYEE_EDIT", mutate(`UPDATE employees SET name=@name::text,hire_date=@hireDate::date,employee_id=@employeeId::text WHERE id=@id::uuid AND trim(@name::text)<>'' AND trim(@employeeId::text)<>''`))
	registerEndpoint("POST /api/employees/{id}/salary-components", scope, "EMPLOYEE_EDIT", insertRow(`INSERT INTO employee_salary_components(employee_id,salary_component_id,amount,effective_date) SELECT @id::uuid,id,@amount::numeric,@effectiveDate::date FROM salary_components WHERE id=@salaryComponentId::uuid AND active AND @amount::numeric>=0`))
	registerEndpoint("PUT /api/employees/{id}/salary-components/{child}", scope, "EMPLOYEE_EDIT", mutate(`UPDATE employee_salary_components SET amount=@amount::numeric,effective_date=@effectiveDate::date WHERE id=@child::uuid AND employee_id=@id::uuid AND @amount::numeric>=0`))
	registerEndpoint("PUT /api/salary-components/{id}", scope, manage, mutate(`UPDATE salary_components SET code=@code::text,name=@name::text,component_type=@componentType WHERE id=@id::uuid AND NOT is_system AND trim(@code::text)<>'' AND trim(@name::text)<>''`))
	registerEndpoint("DELETE /api/salary-components/{id}", scope, manage, mutate("DELETE FROM salary_components WHERE id=@id::uuid AND NOT is_system AND NOT EXISTS(SELECT FROM employee_salary_components WHERE salary_component_id=@id::uuid)"))
	registerEndpoint("POST /api/payroll/schedule", scope, "PAYROLL_CREATE PAYROLL_APPROVE", perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
		if _, e := tx.Exec(ctx, "LOCK TABLE payroll_schedule IN EXCLUSIVE MODE"); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, "DELETE FROM payroll_schedule"); e != nil {
			return e
		}
		return execute(`INSERT INTO payroll_schedule(day_of_month,base_salary,jkk_risk_class,auto_calculate,auto_approve)
 SELECT @dayOfMonth::int,@baseSalary::numeric,coalesce(@jkkRiskClass::int,1),coalesce(@autoCalculate::boolean,true),coalesce(@autoApprove::boolean,false) WHERE @baseSalary::numeric>0`)(ctx, tx, a)
	}))
	registerEndpoint("DELETE /api/payroll/schedule", scope, "PAYROLL_CREATE PAYROLL_APPROVE", mutate("DELETE FROM payroll_schedule"))
	registerEndpoint("POST /payroll/create", "", "PAYROLL_CREATE", insertRow(`INSERT INTO payroll_runs(payroll_period,period_start,period_end) SELECT @period::text,(@period::text||'-01')::date,(@period::text||'-01')::date+interval '1 month - 1 day' WHERE @period::text ~ '^[0-9]{4}-[0-9]{2}$'`))
	registerEndpoint("POST /payroll/{id}/cancel", "", "PAYROLL_CANCEL", mutate(`UPDATE payroll_runs SET status='CANCELLED',cancel_reason=@reason::text,cancelled_at=now() WHERE id=@id::uuid AND status IN ('DRAFT','CALCULATED','APPROVED') AND trim(@reason::text)<>''`))
	registerEndpoint("POST /payroll/{id}/delete", "", "PAYROLL_CREATE", mutate("DELETE FROM payroll_runs WHERE id=@id::uuid AND status IN ('DRAFT','CANCELLED') AND id_transaction IS NULL"))
	for _, api := range []bool{false, true} {
		prefix, sc, calc, del := "/payroll/{id}/", "", "recalculate", "POST /payroll/{id}/additions/{child}/delete"
		if api {
			prefix, sc, calc, del = "/api"+prefix, scope, "calculate", "DELETE /api/payroll/{id}/additions/{child}"
		}
		registerEndpoint("POST "+prefix+calc, sc, "PAYROLL_CREATE", perform(recalculatePayroll))
		registerEndpoint("POST "+prefix+"approve", sc, "PAYROLL_APPROVE", mutate(`UPDATE payroll_runs SET status='APPROVED' WHERE id=@id::uuid AND status='CALCULATED'`))
		registerEndpoint("POST "+prefix+"post", sc, "PAYROLL_POST", perform(postPayroll))
		registerEndpoint("POST "+prefix+"additions", sc, "PAYROLL_CREATE", insertRow(`WITH editable AS (UPDATE payroll_runs SET status='DRAFT' WHERE id=@id::uuid AND status IN ('DRAFT','CALCULATED') RETURNING id)
 INSERT INTO payroll_additions(id,id_payroll_run,id_employee,addition_type,amount,description) SELECT gen_random_uuid(),id,@employeeId::uuid,coalesce(@additionType::text,@type::text),@amount::numeric,@description FROM editable WHERE @amount::numeric>0`))
		registerEndpoint(del, sc, "PAYROLL_CREATE", mutate(`WITH editable AS (UPDATE payroll_runs SET status='DRAFT' WHERE id=@id::uuid AND status IN ('DRAFT','CALCULATED') RETURNING id)
 DELETE FROM payroll_additions WHERE id=@child::uuid AND id_payroll_run IN(SELECT id FROM editable)`))
	}
	registerEndpoint("GET /api/payroll/reconciliation", "tax-export:read", "PAYROLL_VIEW", readRows(payrollComparison+" WHERE left(payroll_period,4)=@year::text ORDER BY payroll_period"))
	registerEndpoint("GET /api/payroll/reconciliation/{period}", "tax-export:read", "PAYROLL_VIEW", readRows(payrollComparison+" WHERE payroll_period=@period"))
}

const payrollComparison = `SELECT payroll_period "payrollPeriod",r.status,total_gross "grossSalary",
 total_pph21 "pph21",t.amount "journalAmount",
 total_net_pay-coalesce(p.annual,0) "remainingAtYearEnd",total_net_pay-coalesce(p.paid,0) "remainingNet",
 total_gross+CASE WHEN r.notes='ACTUAL' THEN total_company_bpjs ELSE 0 END-coalesce(t.amount,0) difference
 FROM payroll_runs r LEFT JOIN transactions t ON t.id=r.id_transaction AND t.status='POSTED' AND t.deleted_at IS NULL
 LEFT JOIN LATERAL (SELECT sum(amount) paid,
 sum(amount) FILTER(WHERE payment_date<=make_date(extract(year from r.period_end)::int,12,31)) annual
 FROM payroll_payments WHERE id_payroll_run=r.id AND liability='NET_PAY') p ON true`

func recalculatePayroll(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var start time.Time
	if err := tx.QueryRow(ctx, "SELECT period_start FROM payroll_runs WHERE id=$1 AND status IN ('DRAFT','CALCULATED') FOR UPDATE", a["id"]).Scan(&start); err != nil {
		return err
	}
	risk := value(a, "jkkRiskClass")
	if risk == "" {
		risk = "1"
	}
	return calculateRun(ctx, tx, pgx.NamedArgs{"existing": a["id"], "date": start.Format(time.DateOnly), "fallback": a["baseSalary"], "risk": risk})
}
