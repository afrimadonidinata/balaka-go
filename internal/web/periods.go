package web

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Posting takes a shared lock before it reads period status. Year closing and
// reversal hold the exclusive counterpart until every entry is committed.
func lockYear(ctx context.Context, tx pgx.Tx, year int, exclusive bool) error {
	query := "SELECT pg_advisory_xact_lock_shared(1701,$1)"
	if exclusive {
		query = "SELECT pg_advisory_xact_lock(1701,$1)"
	}
	_, err := tx.Exec(ctx, query, year)
	return err
}

const earningsSQL = `SELECT a.id,a.account_type, sum(j.credit_amount-j.debit_amount) AS balance
 FROM transactions t JOIN journal_entries j ON t.id=j.id_transaction JOIN chart_of_accounts a ON j.id_account=a.id
 WHERE t.transaction_date BETWEEN make_date($1,1,1) AND make_date($1,12,31)
 AND t.status='POSTED' AND NOT t.closing_entry AND t.deleted_at IS NULL AND j.posted_at IS NOT NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL AND a.account_type IN ('REVENUE','EXPENSE')
 GROUP BY a.id HAVING sum(j.credit_amount-j.debit_amount)<>0`

func yearClosed(ctx context.Context, tx pgx.Tx, year int) (bool, error) {
	var closed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM transactions WHERE reference_number LIKE $1 AND closing_entry AND status='POSTED' AND deleted_at IS NULL)`, fmt.Sprintf("CLOSING-%d-%%", year)).Scan(&closed)
	return closed, err
}

type closingYear struct{}

func closeYear(ctx context.Context, tx pgx.Tx, year int, user string, reverse bool) error {
	if err := lockYear(ctx, tx, year, true); err != nil {
		return err
	}
	closed, e := yearClosed(ctx, tx, year)
	if e != nil || closed != reverse {
		return conflict
	}
	if reverse {
		_, e = tx.Exec(ctx, `WITH reversed AS (UPDATE transactions SET status='VOID',void_reason='CANCELLED',voided_by=$1,voided_at=now() WHERE reference_number LIKE $2 AND closing_entry AND status='POSTED' RETURNING id)
 UPDATE journal_entries SET voided_at=now(),void_reason='Year closing reversed' WHERE id_transaction IN (SELECT id FROM reversed)`, user, fmt.Sprintf("CLOSING-%d-%%", year))
		return e
	}
	var current, retained string
	var coffee bool
	if e = tx.QueryRow(ctx, `SELECT a.id::text,b.id::text,EXISTS(SELECT FROM company_config WHERE industry='coffee-shop') FROM chart_of_accounts a,chart_of_accounts b WHERE a.account_code='3.2.02' AND b.account_code='3.2.01' AND a.account_type='EQUITY' AND b.account_type='EQUITY' AND a.active AND b.active`).Scan(&current, &retained, &coffee); e != nil {
		return e
	}
	// The coffee shop chart uses 3.2.01 for current earnings.
	if coffee {
		current, retained = retained, current
	}
	var pending bool
	if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM transactions WHERE extract(year FROM transaction_date)::int=$1 AND status='DRAFT' AND deleted_at IS NULL)", year).Scan(&pending); e != nil || pending {
		return conflict
	}
	rows, e := list(ctx, tx, `WITH balances AS (`+earningsSQL+`) SELECT id,balance::text FROM (SELECT id,balance,CASE WHEN account_type='REVENUE' THEN 1 ELSE 2 END AS pos FROM balances UNION ALL SELECT $2::uuid,sum(balance),3 FROM balances HAVING sum(balance)<>0) sorted ORDER BY pos,id`, year, current)
	if e != nil || len(rows) == 0 {
		return conflict
	}
	ctx = context.WithValue(ctx, closingYear{}, year)
	for i, row := range rows {
		debit, credit := row["id"].(string), current
		if debit == current {
			credit = retained
		}
		value := row["balance"].(string)
		if strings.HasPrefix(value, "-") {
			debit, credit = credit, debit
			value = value[1:]
		}
		in := posting{TransactionDate: fmt.Sprintf("%d-12-31", year), Description: "Jurnal penutup tahun", Category: "CLOSING", Lines: []line{{AccountID: debit, Debit: json.Number(value)}, {AccountID: credit, Credit: json.Number(value)}}}
		id, err := createJournal(ctx, tx, in, user, "", true)
		if err != nil {
			return err
		}
		if err = postJournal(ctx, tx, id, user); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE transactions SET reference_number=$2 WHERE id=$1", id, fmt.Sprintf("CLOSING-%d-%02d", year, i+1)); err != nil {
			return err
		}
	}
	return nil
}
func (s *Server) periods(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	if !security.Can(roles, "FISCAL_PERIOD_VIEW") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	year := time.Now().Year()
	if raw := r.FormValue("year"); raw != "" {
		year, _ = strconv.Atoi(raw)
	}
	if r.Method == "POST" && r.FormValue("year") == "" {
		id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/fiscal-periods/"), "/")
		if uuid.MatchString(id) && s.db.QueryRow(ctx, "SELECT year FROM fiscal_periods WHERE id=$1", id).Scan(&year) != nil {
			s.fail(w, 404)
			return
		}
	}
	if year < 2000 || year > 2100 {
		s.fail(w, 400)
		return
	}
	if r.Method == "POST" {
		if !security.Can(roles, "FISCAL_PERIOD_MANAGE") {
			s.fail(w, 403)
			return
		}
		e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if strings.HasPrefix(r.URL.Path, "/reports/fiscal-closing") {
				if r.PostForm.Get("confirm") != "yes" || !security.Can(roles, "JOURNAL_POST") {
					return invalid
				}
				return closeYear(ctx, tx, year, user, r.URL.Path == "/reports/fiscal-closing/reverse")
			}
			if err := lockYear(ctx, tx, year, true); err != nil {
				return err
			}
			if closed, err := yearClosed(ctx, tx, year); err != nil || closed {
				return conflict
			}
			if r.URL.Path == "/fiscal-periods/generate-year" {
				_, err := tx.Exec(ctx, "INSERT INTO fiscal_periods(year,month) SELECT $1,m FROM generate_series(1,12) m ON CONFLICT DO NOTHING", year)
				return err
			}
			id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/fiscal-periods/"), "/")
			sql := map[string]string{
				"close-month": `UPDATE fiscal_periods f SET status='MONTH_CLOSED',month_closed_at=now(),month_closed_by=$3 WHERE id=$1 AND year=$2 AND status='OPEN' AND NOT EXISTS(SELECT FROM transactions WHERE transaction_date>=make_date(f.year,f.month,1) AND transaction_date<make_date(f.year,f.month,1)+interval '1 month' AND status='DRAFT' AND deleted_at IS NULL)`,
				"file-tax":    `UPDATE fiscal_periods SET status='TAX_FILED',tax_filed_at=now(),tax_filed_by=$3 WHERE id=$1 AND year=$2 AND status='MONTH_CLOSED'`,
				"reopen":      `UPDATE fiscal_periods SET status='OPEN',month_closed_at=NULL,month_closed_by=NULL WHERE id=$1 AND year=$2 AND status='MONTH_CLOSED' AND $3::text<>''`,
			}[action]
			if sql == "" {
				return invalid
			}
			tag, e := tx.Exec(ctx, sql, id, year, user)
			if e != nil || tag.RowsAffected() != 1 {
				return conflict
			}
			return nil
		})
		if e != nil {
			s.fail(w, 409)
			return
		}
		base := "/fiscal-periods"
		if strings.HasPrefix(r.URL.Path, "/reports/") {
			base = "/reports/fiscal-closing"
		}
		redirect(w, r, base+"?year="+strconv.Itoa(year))
		return
	}
	rows, e := list(ctx, s.db, "SELECT id,month,status,(ARRAY['Januari','Februari','Maret','April','Mei','Juni','Juli','Agustus','September','Oktober','November','Desember'])[month] AS label FROM fiscal_periods WHERE year=$1 ORDER BY month", year)
	if e != nil {
		s.fail(w, 500)
		return
	}
	var net string
	var closed bool
	e = s.db.QueryRow(ctx, `WITH balances AS (`+earningsSQL+`) SELECT coalesce(sum(balance),0)::text,EXISTS(SELECT FROM transactions WHERE status='POSTED' AND closing_entry AND reference_number LIKE $2) FROM balances`, year, fmt.Sprintf("CLOSING-%d-%%", year)).Scan(&net, &closed)
	if e != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, "periods", obj{"Manage": security.Can(roles, "FISCAL_PERIOD_MANAGE"), "Close": security.Can(roles, "FISCAL_PERIOD_MANAGE") && security.Can(roles, "JOURNAL_POST"), "Rows": rows, "Year": year, "Net": net, "Closed": closed}, 200)
}
