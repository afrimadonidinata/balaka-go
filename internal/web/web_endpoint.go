package web

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Dispatch session routes after the login, MFA and CSRF checks.
func (s *Server) compatibleForm(w http.ResponseWriter, r *http.Request, user string, roles []string) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) < 2 {
		return false
	}
	path, id := parts[0], parts[1]
	if r.Method == "GET" {
		if r.URL.Path == "/reports/rekonsiliasi-fiskal" {
			if !security.Can(roles, "FISCAL_PERIOD_VIEW") {
				s.fail(w, 403)
				return true
			}
			year, err := strconv.Atoi(r.URL.Query().Get("year"))
			if err != nil || year < 2000 || year > 2100 {
				s.fail(w, 400)
				return true
			}
			rows, err := list(r.Context(), s.db, "SELECT description,amount,status FROM fiscal_adjustments WHERE year=$1 ORDER BY description", year)
			if err != nil {
				s.fail(w, 500)
				return true
			}
			s.accountPage(w, r, "Rekonsiliasi Fiskal", obj{"Adjustments": rows, "FiscalYear": year}, 200)
			return true
		}
		var query, perm string
		switch path {
		case "fiscal-periods":
			perm, query = "FISCAL_PERIOD_VIEW", "SELECT year,month,status FROM fiscal_periods WHERE id=$1"
		case "analysis-reports":
			perm, query = "ANALYSIS_REPORT_VIEW", "SELECT title,executive_summary FROM analysis_reports WHERE id=$1 AND deleted_at IS NULL"
		case "drafts":
			perm, query = "DRAFT_VIEW", "SELECT merchant_name,amount,status FROM draft_transactions WHERE id=$1"
		case "amortization":
			perm, query = "AMORTIZATION_VIEW", "SELECT name,total_amount,status FROM amortization_schedules WHERE id=$1 AND deleted_at IS NULL"
		case "payroll":
			perm, query = "PAYROLL_VIEW", "SELECT payroll_period,total_gross,status FROM payroll_runs WHERE id=$1"
		case "transactions":
			perm, query = "TRANSACTION_VIEW", `SELECT description,amount,status,(SELECT string_agg(original_filename,', ') FROM documents d WHERE d.id_transaction=t.id AND d.deleted_at IS NULL) documents FROM transactions t WHERE id=$1 AND deleted_at IS NULL`
		}
		if len(parts) != 2 || !uuid.MatchString(id) || query == "" {
			return false
		}
		if !security.Can(roles, perm) {
			s.fail(w, 403)
			return true
		}
		rows, err := list(r.Context(), s.db, query, id)
		if err != nil || len(rows) != 1 {
			s.fail(w, 404)
			return true
		}
		title := map[string]string{"fiscal-periods": "Periode Fiskal", "payroll": "Payroll", "amortization": "Amortisasi", "transactions": "Transaksi", "drafts": "Draf", "analysis-reports": "Laporan"}[path]
		s.accountPage(w, r, "Detail "+title, obj{"Record": rows[0]}, 200)
		return true
	}
	if r.Method != "POST" {
		return false
	}
	if path == "drafts" && len(parts) == 3 && uuid.MatchString(id) && parts[2] == "approve" {
		data, _ := json.Marshal(obj{"templateId": r.PostForm.Get("templateId")})
		r.Body = io.NopCloser(bytes.NewReader(data))
		s.webJSON(w, r, user, roles, "approve", id)
		return true
	}
	if path == "reports" && id == "fiscal-closing" && len(parts) == 4 && (parts[3] == "execute" || parts[3] == "reverse") {
		r.PostForm.Set("year", parts[2])
		r.PostForm.Set("confirm", "yes")
		r.Form.Set("year", parts[2])
		r.URL.Path = "/reports/fiscal-closing"
		if parts[3] == "reverse" {
			r.URL.Path += "/reverse"
		}
		s.periods(w, r, user, roles)
		return true
	}
	if (path == "invoices" || path == "bills") && len(parts) == 3 && (parts[2] == "payments" || path == "bills" && parts[2] == "approve") {
		invoice := path == "invoices"
		perm, sql := "BILL_MARK_PAID", "SELECT id::text FROM bills WHERE bill_number=$1"
		if invoice {
			perm, sql = "INVOICE_MARK_PAID", "SELECT id::text FROM invoices WHERE invoice_number=$1"
		} else if parts[2] == "approve" {
			perm = "BILL_APPROVE"
		}
		if !security.Can(roles, perm) {
			s.fail(w, 403)
			return true
		}
		ctx := r.Context()
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			var key string
			if err := tx.QueryRow(ctx, sql, id).Scan(&key); err != nil {
				return err
			}
			if parts[2] == "approve" {
				return approveBill(ctx, tx, key, user)
			}
			get := r.PostForm.Get
			return recordPayment(ctx, tx, pgx.NamedArgs{"actor": user, "id": key, "date": get("paymentDate"), "method": get("paymentMethod"), "ref": get("referenceNumber"), "amount": get("amount"), "notes": get("notes")}, invoice)
		})
		if err != nil {
			s.fail(w, 409)
		} else {
			redirect(w, r, r.URL.Path[:strings.LastIndex(r.URL.Path, "/")])
		}
		return true
	}
	return false
}
func init() {
	const edit = "AMORTIZATION_EDIT"
	const post = "AMORTIZATION_POST"
	registerEndpoint("POST /amortization", "", "AMORTIZATION_CREATE", createSchedule)
	registerEndpoint("POST /amortization/{id}", "", edit, mutate(`UPDATE amortization_schedules SET name=@name::text,updated_at=now() WHERE id=@id::uuid AND status='ACTIVE' AND deleted_at IS NULL AND trim(@name::text)<>''`))
	registerEndpoint("POST /amortization/{id}/cancel", "", edit, mutate("UPDATE amortization_schedules SET status='CANCELLED' WHERE id=@id::uuid AND status='ACTIVE' AND deleted_at IS NULL"))
	registerEndpoint("POST /amortization/{id}/delete", "", edit, mutate("UPDATE amortization_schedules SET deleted_at=now() WHERE id=@id::uuid AND completed_periods=0 AND deleted_at IS NULL"))
	for _, action := range []string{"post", "skip", "post-all", "batch"} {
		path := "/amortization/{id}/entries/{child}/" + action
		if action == "post-all" {
			path = "/amortization/{id}/entries/post-all"
		}
		if action == "batch" {
			path = "/amortization/batch/process"
		}
		registerEndpoint("POST "+path, "", post, perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			rows, e := list(ctx, tx, `SELECT s.id,s.id_source_account source,s.id_target_account target,e.id entry,e.amount::text amount,e.period_end::text finish
 FROM amortization_schedules s JOIN amortization_entries e ON e.id_schedule=s.id
 WHERE s.deleted_at IS NULL AND s.status='ACTIVE' AND e.status='PENDING'
 AND (CASE WHEN $1::text='' THEN s.auto_post AND e.period_end<=current_date ELSE s.id=nullif($1,'')::uuid END)
 AND ($2::text='' OR e.id=nullif($2,'')::uuid) ORDER BY s.id,e.period_number FOR UPDATE OF s,e`, a["id"], a["child"])
			if e != nil {
				return e
			}
			if len(rows) == 0 && action != "batch" {
				return conflict
			}
			for _, row := range rows {
				amount := dec(value(row, "amount"))
				if action == "skip" {
					if _, e = tx.Exec(ctx, "UPDATE amortization_entries SET status='SKIPPED' WHERE id=$1", row["entry"]); e != nil {
						return e
					}
					amount = amount.Sub(amount)
				} else {
					trx, err := book(ctx, tx, value(a, "actor"), value(row, "finish"), "Amortisasi", entry(value(row, "target"), amount), entry(value(row, "source"), amount.Neg()))
					if err != nil {
						return err
					}
					if _, e = tx.Exec(ctx, `UPDATE amortization_entries SET status='POSTED',posted_at=now(),id_journal_entry=j.id,journal_number=j.journal_number FROM journal_entries j WHERE amortization_entries.id=$1 AND j.id_transaction=$2 AND j.debit_amount>0`, row["entry"], trx); e != nil {
						return e
					}
				}
				if _, e = tx.Exec(ctx, `UPDATE amortization_schedules SET completed_periods=completed_periods+1,amortized_amount=amortized_amount+$2::text::numeric,remaining_amount=remaining_amount-$2::text::numeric,status=CASE WHEN completed_periods+1=total_periods THEN 'COMPLETED' ELSE status END WHERE id=$1`, row["id"], amount.String()); e != nil {
					return e
				}
			}
			return nil
		}))
	}
}
func createSchedule(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
	start, e := time.Parse(time.DateOnly, value(a, "startDate"))
	if e != nil {
		return nil, invalid
	}
	end, e := time.Parse(time.DateOnly, value(a, "endDate"))
	if e != nil || end.Before(start) || start.Day() != 1 || end.AddDate(0, 0, 1).Day() != 1 {
		return nil, invalid
	}
	step := 1
	if a["frequency"] == "QUARTERLY" {
		step = 3
	}
	months := 12*(end.Year()-start.Year()) + int(end.Month()-start.Month()) + 1
	if months%step != 0 || months > 1200 {
		return nil, invalid
	}
	a["n"], a["step"] = strconv.Itoa(months/step), step
	row, e := insertRow(`INSERT INTO amortization_schedules(id,code,name,schedule_type,id_source_account,id_target_account,total_amount,period_amount,remaining_amount,start_date,end_date,frequency,total_periods,auto_post)
 SELECT gen_random_uuid(),@code,@name,@scheduleType,@sourceAccountId::uuid,@targetAccountId::uuid,@totalAmount::numeric,trunc(@totalAmount::numeric/@n::int,2),@totalAmount::numeric,@startDate::date,@endDate::date,@frequency,@n::int,coalesce(@autoPost::boolean,false) WHERE @totalAmount::numeric>0 AND @sourceAccountId::uuid<>@targetAccountId::uuid`)(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO amortization_entries(id,id_schedule,period_number,period_start,period_end,amount)
 SELECT gen_random_uuid(),id,n,start_date+make_interval(months=>(n-1)*$2::int),start_date+make_interval(months=>n*$2::int)-interval '1 day',CASE WHEN n=total_periods THEN total_amount-(n-1)*period_amount ELSE period_amount END FROM amortization_schedules CROSS JOIN LATERAL generate_series(1,total_periods) n WHERE id=$1`, row.(createdRow).ID, step)
	return row, e
}
