package web

import (
	"context"
	"encoding/json"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"strings"
	"time"
)

func nextRun(date time.Time, frequency string, weekends bool) time.Time {
	switch frequency {
	case "DAILY":
		date = date.AddDate(0, 0, 1)
	case "WEEKLY":
		date = date.AddDate(0, 0, 7)
	case "MONTHLY":
		date = date.AddDate(0, 1, 0)
	case "QUARTERLY":
		date = date.AddDate(0, 3, 0)
	case "YEARLY":
		date = date.AddDate(1, 0, 0)
	default:
		return time.Time{}
	}
	for weekends && (date.Weekday() == time.Saturday || date.Weekday() == time.Sunday) {
		date = date.AddDate(0, 0, 1)
	}
	return date
}

// RunDue locks each schedule independently. A failed posting rolls back to
// a savepoint so its failure can be recorded without affecting other items.
func RunDue(ctx context.Context, db *pgxpool.Pool) error {
	due, e := list(ctx, db, `SELECT id,next_run_date FROM recurring_transactions WHERE status='ACTIVE' AND deleted_at IS NULL AND next_run_date<=current_date AND (end_date IS NULL OR next_run_date<=end_date) AND (max_occurrences IS NULL OR total_runs<max_occurrences) ORDER BY next_run_date,id LIMIT 500`)
	if e != nil {
		return e
	}
	for _, row := range due {
		e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var in posting
			var date time.Time
			var auto, skip bool
			var amount, freq, owner string
			id := row["id"]
			err := tx.QueryRow(ctx, `SELECT next_run_date,amount::text,description,id_journal_template::text,frequency,auto_post,skip_weekends,coalesce(created_by,'scheduler') FROM recurring_transactions WHERE id=$1 AND next_run_date::text=$2 AND status='ACTIVE' AND deleted_at IS NULL FOR UPDATE SKIP LOCKED`, id, row["next_run_date"]).Scan(&date, &amount, &in.Description, &in.TemplateID, &freq, &auto, &skip, &owner)
			if err == pgx.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			in.TransactionDate = date.Format(time.DateOnly)
			in.Amount = json.Number(amount)
			if err = tx.QueryRow(ctx, `SELECT coalesce(json_object_agg(l.account_hint,m.id_account::text),'{}') FROM recurring_transaction_account_mappings m JOIN journal_template_lines l ON l.id=m.id_template_line WHERE id_recurring_transaction=$1 AND l.account_hint IS NOT NULL`, id).Scan(&in.AccountSlots); err != nil {
				return err
			}
			next := nextRun(date, freq, skip)
			var trx string
			err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
				if next.IsZero() {
					return invalid
				}
				var e error
				trx, e = createJournal(ctx, sp, in, owner, "recurring:"+id.(string)+":"+in.TransactionDate, false)
				if e == nil && auto {
					e = postJournal(ctx, sp, trx, owner)
				}
				return e
			})
			if err != nil {
				_, err = tx.Exec(ctx, `INSERT INTO recurring_transaction_logs(id_recurring_transaction,scheduled_date,executed_at,status,error_message) VALUES($1,$2,now(),'FAILED','Check fiscal period, template and account mappings')`, id, date)
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO recurring_transaction_logs(id_recurring_transaction,scheduled_date,executed_at,id_transaction,status) VALUES($1,$2,now(),$3,'SUCCESS')`, id, date, trx); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE recurring_transactions SET total_runs=total_runs+1,last_run_date=next_run_date,next_run_date=$2,status=CASE WHEN max_occurrences<=total_runs+1 OR end_date<$2 THEN 'COMPLETED' ELSE status END,row_version=row_version+1 WHERE id=$1`, id, next)
			return err
		})
		if e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) activity(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	recurring := strings.HasPrefix(r.URL.Path, "/recurring")
	page, perm := "transactions", "TRANSACTION_VIEW"
	if recurring {
		page = "recurring"
		perm = "RECURRING_VIEW"
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	if r.Method == "POST" {
		f := r.PostForm
		var err error
		switch r.URL.Path {
		case "/recurring/run":
			if !security.Can(roles, "RECURRING_EDIT") || !security.Can(roles, "TRANSACTION_POST") {
				s.fail(w, 403)
				return
			}
			err = RunDue(ctx, s.db)
		case "/recurring/new":
			if !security.Can(roles, "RECURRING_CREATE") || !security.Can(roles, "TRANSACTION_CREATE") || f.Has("auto") && !security.Can(roles, "TRANSACTION_POST") {
				s.fail(w, 403)
				return
			}
			date, e := time.Parse(time.DateOnly, f.Get("start"))
			if e != nil || date.Day() > 28 || nextRun(date, f.Get("frequency"), false).IsZero() || !money.MatchString(f.Get("amount")) || strings.Trim(f.Get("amount"), "0.") == "" || strings.TrimSpace(f.Get("name")) == "" {
				s.fail(w, 400)
				return
			}
			err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				var id string
				e := tx.QueryRow(ctx, `INSERT INTO recurring_transactions(id,name,id_journal_template,amount,description,frequency,start_date,next_run_date,day_of_month,auto_post,created_by) VALUES(gen_random_uuid(),$1,$2,$3::text::numeric,$1,$4,$5,$5,$6,$7,$8) RETURNING id::text`, f.Get("name"), f.Get("template"), f.Get("amount"), f.Get("frequency"), date, date.Day(), f.Has("auto"), user).Scan(&id)
				if e != nil {
					return e
				}
				_, e = tx.Exec(ctx, `INSERT INTO recurring_transaction_account_mappings(id_recurring_transaction,id_template_line,id_account) SELECT $1,id,$2 FROM journal_template_lines WHERE id_journal_template=$3 AND account_hint='BANK' AND id_account IS NULL`, id, f.Get("bank"), f.Get("template"))
				return e
			})
		case "/transactions/tag":
			if !security.Can(roles, "TAG_CREATE") || !security.Can(roles, "TRANSACTION_EDIT") {
				s.fail(w, 403)
				return
			}
			code := strings.ToUpper(strings.TrimSpace(f.Get("tag")))
			if code == "" {
				s.fail(w, 400)
				return
			}
			err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				var group, tag string
				if e := tx.QueryRow(ctx, `INSERT INTO tag_types(id,code,name) VALUES(gen_random_uuid(),'GENERAL','Umum') ON CONFLICT(code) DO UPDATE SET code=excluded.code RETURNING id::text`).Scan(&group); e != nil {
					return e
				}
				if e := tx.QueryRow(ctx, `INSERT INTO tags(id,id_tag_type,code,name) VALUES(gen_random_uuid(),$1,$2,$3) ON CONFLICT(id_tag_type,code) DO UPDATE SET code=excluded.code RETURNING id::text`, group, code, f.Get("tag")).Scan(&tag); e != nil {
					return e
				}
				_, e := tx.Exec(ctx, "INSERT INTO transaction_tags(id_transaction,id_tag) VALUES($1,$2) ON CONFLICT DO NOTHING", f.Get("id"), tag)
				return e
			})
		default:
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 400)
			return
		}
		redirect(w, r, "/"+page)
		return
	}
	d := obj{}
	var e error
	if recurring {
		d["Templates"], e = list(ctx, s.db, `SELECT id,template_name FROM journal_templates t WHERE active AND is_current_version AND NOT EXISTS(SELECT FROM journal_template_lines WHERE id_journal_template=t.id AND id_account IS NULL AND coalesce(account_hint,'')<>'BANK') ORDER BY template_name`)
		if e == nil {
			d["Banks"], e = list(ctx, s.db, "SELECT id,account_name FROM chart_of_accounts WHERE active AND is_cash_bank ORDER BY account_code")
		}
		if e == nil {
			d["Rows"], e = list(ctx, s.db, `SELECT name,frequency,total_runs,next_run_date,status,(SELECT status FROM recurring_transaction_logs WHERE id_recurring_transaction=t.id ORDER BY executed_at DESC LIMIT 1) AS last FROM recurring_transactions t WHERE deleted_at IS NULL ORDER BY name`)
		}
	} else {
		d["Rows"], e = list(ctx, s.db, `SELECT id,transaction_number,transaction_date,description,status,amount::text,labels FROM transactions t LEFT JOIN LATERAL (SELECT string_agg(code,', ' ORDER BY code) labels,array_agg(code) codes FROM tags a JOIN transaction_tags b ON a.id=b.id_tag WHERE b.id_transaction=t.id) l ON true WHERE deleted_at IS NULL AND ($1='' OR upper($1)=ANY(codes)) ORDER BY transaction_date DESC,created_at DESC LIMIT 200`, r.URL.Query().Get("tag"))
	}
	if e != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, page, d, 200)
}
