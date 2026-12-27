package web

import (
	"context"
	"encoding/csv"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
	"time"
)

func (s *Server) reconcile(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	if !security.Can(roles, "BANK_RECONCILIATION_VIEW") {
		s.fail(w, 403)
		return
	}
	canImport := security.Can(roles, "BANK_RECONCILIATION_IMPORT") && security.Can(roles, "BANK_RECONCILIATION_MATCH") && security.Can(roles, "BANK_RECONCILIATION_CONFIG")
	if r.Method == "POST" {
		if !canImport {
			s.fail(w, 403)
			return
		}
		f := r.PostForm
		rows, err := csv.NewReader(strings.NewReader(f.Get("csv"))).ReadAll()
		if err != nil || len(rows) == 0 || len(rows[0]) != 4 || !money.MatchString(f.Get("opening")) || !money.MatchString(f.Get("closing")) {
			s.fail(w, 400)
			return
		}
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			start, end := rows[0][0], rows[0][0]
			for _, row := range rows {
				if _, e := time.Parse(time.DateOnly, row[0]); e != nil || !money.MatchString(row[2]) || !money.MatchString(row[3]) || (strings.Trim(row[2], "0.") == "") == (strings.Trim(row[3], "0.") == "") {
					return invalid
				}
				start = min(start, row[0])
				end = max(end, row[0])
			}
			var bank, config, statement, recon string
			account := f.Get("account")
			if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "bank:"+account); e != nil {
				return e
			}
			e := tx.QueryRow(ctx, "SELECT id::text FROM company_bank_accounts WHERE id_account=$1 AND active ORDER BY is_default DESC LIMIT 1", account).Scan(&bank)
			if e == pgx.ErrNoRows {
				e = tx.QueryRow(ctx, `INSERT INTO company_bank_accounts(bank_name,account_number,account_name,id_account) SELECT account_name,$2,account_name,id FROM chart_of_accounts WHERE id=$1 AND active AND is_cash_bank AND trim($2::varchar)<>'' RETURNING id::text`, account, f.Get("number")).Scan(&bank)
			}
			if e != nil {
				return e
			}
			e = tx.QueryRow(ctx, `INSERT INTO bank_statement_parser_configs(id,bank_type,config_name,date_column,description_column,debit_column,credit_column,date_format,skip_header_rows) VALUES(gen_random_uuid(),'CUSTOM','CSV ISO',0,1,2,3,'yyyy-MM-dd',0) RETURNING id::text`).Scan(&config)
			if e != nil {
				return e
			}
			e = tx.QueryRow(ctx, `INSERT INTO bank_statements(id,id_bank_account,id_parser_config,statement_period_start,statement_period_end,opening_balance,closing_balance,original_filename,total_items,imported_at,imported_by) VALUES(gen_random_uuid(),$1,$2,$3::text::date,$4::text::date,$5::text::numeric,$6::text::numeric,'statement.csv',$7,now(),$8) RETURNING id::text`, bank, config, start, end, f.Get("opening"), f.Get("closing"), len(rows), user).Scan(&statement)
			if e != nil {
				return e
			}
			for i, row := range rows {
				if _, e = tx.Exec(ctx, `INSERT INTO bank_statement_items(id_bank_statement,line_number,transaction_date,description,debit_amount,credit_amount) VALUES($1,$2,$3::text::date,$4,$5::text::numeric,$6::text::numeric)`, statement, i+1, row[0], row[1], row[2], row[3]); e != nil {
					return e
				}
			}
			e = tx.QueryRow(ctx, `WITH sums AS (SELECT sum(debit_amount) d,sum(credit_amount) c FROM bank_statement_items WHERE id_bank_statement=$1)
 UPDATE bank_statements SET total_debit=d,total_credit=c FROM sums WHERE id=$1 AND opening_balance+c-d=closing_balance RETURNING id::text`, statement).Scan(&statement)
			if e != nil {
				return e
			}
			e = tx.QueryRow(ctx, `INSERT INTO bank_reconciliations(id,id_bank_account,id_bank_statement,period_start,period_end,status,total_statement_items,bank_balance,created_by) SELECT gen_random_uuid(),id_bank_account,id,statement_period_start,statement_period_end,'IN_PROGRESS',total_items,closing_balance,$2 FROM bank_statements WHERE id=$1 RETURNING id::text`, statement, user).Scan(&recon)
			if e != nil {
				return e
			}
			return matchStatement(ctx, tx, statement, account, recon, user)
		})
		if err != nil {
			s.fail(w, 400)
			return
		}
		redirect(w, r, "/bank-reconciliation")
		return
	}
	banks, e := list(ctx, s.db, "SELECT id,account_name FROM chart_of_accounts WHERE active AND is_cash_bank ORDER BY account_code")
	if e != nil {
		s.fail(w, 500)
		return
	}
	rows, e := list(ctx, s.db, `SELECT period_start,period_end,matched_count,unmatched_bank_count,unmatched_book_count,bank_balance::text,book_balance::text,
 (bank_balance-book_balance)::text difference,bank_balance=book_balance balanced,a.account_name
 FROM bank_reconciliations r LEFT JOIN company_bank_accounts b ON b.id=r.id_bank_account
 LEFT JOIN chart_of_accounts a ON a.id=b.id_account WHERE r.deleted_at IS NULL ORDER BY r.created_at DESC LIMIT 50`)
	if e != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, "bank", obj{"CanImport": canImport, "Banks": banks, "Rows": rows}, 200)
}

func matchStatement(ctx context.Context, tx pgx.Tx, statement, account, recon, user string) error {
	// Rank equal amounts separately on each side so a book entry cannot
	// satisfy two lines from the same statement.
	_, e := tx.Exec(ctx, `WITH entries AS (
 SELECT t.id,t.transaction_date AS dt,sum(j.debit_amount-j.credit_amount) net FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN bank_statements s ON s.id=$1
 WHERE j.id_account=$2 AND t.status='POSTED' AND j.posted_at IS NOT NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL AND t.deleted_at IS NULL AND t.transaction_date BETWEEN s.statement_period_start AND s.statement_period_end GROUP BY t.id),
 books AS (SELECT *,row_number() OVER(PARTITION BY dt,net ORDER BY id) n FROM entries),
 bank AS (SELECT id,transaction_date dt,credit_amount-debit_amount net,row_number() OVER(PARTITION BY transaction_date,credit_amount-debit_amount ORDER BY line_number) n FROM bank_statement_items WHERE id_bank_statement=$1)
 INSERT INTO reconciliation_items(id_reconciliation,id_statement_item,id_transaction,match_status,match_type,match_confidence)
 SELECT $3,b.id,t.id,CASE WHEN b.id IS NULL THEN 'BOOK_ONLY' WHEN t.id IS NULL THEN 'BANK_ONLY' ELSE 'MATCHED' END,CASE WHEN b.id IS NOT NULL AND t.id IS NOT NULL THEN 'EXACT' END,CASE WHEN b.id IS NOT NULL AND t.id IS NOT NULL THEN 100 ELSE 0 END FROM bank b FULL JOIN books t USING(dt,net,n)`, statement, account, recon)
	if e != nil {
		return e
	}
	return refreshMatches(ctx, tx, recon, account, user)
}
func refreshMatches(ctx context.Context, tx pgx.Tx, recon, account, user string) error {
	_, e := tx.Exec(ctx, `UPDATE bank_statement_items b SET match_status=i.match_status,match_type=i.match_type,id_matched_transaction=i.id_transaction,matched_by=CASE WHEN i.match_status='MATCHED' THEN $2 END,matched_at=CASE WHEN i.match_status='MATCHED' THEN now() END FROM reconciliation_items i WHERE i.id_reconciliation=$1 AND b.id=i.id_statement_item`, recon, user)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `WITH counts AS (SELECT count(*) FILTER(WHERE match_status='MATCHED') m,count(*) FILTER(WHERE match_status='BANK_ONLY') b,count(*) FILTER(WHERE match_status='BOOK_ONLY') t FROM reconciliation_items WHERE id_reconciliation=$1)
 UPDATE bank_reconciliations SET matched_count=m,unmatched_bank_count=b,unmatched_book_count=t,book_balance=(SELECT coalesce(sum(debit_amount-credit_amount),0) FROM journal_entries j JOIN transactions x ON x.id=j.id_transaction WHERE j.id_account=$2 AND x.transaction_date<=period_end AND x.status='POSTED' AND j.deleted_at IS NULL AND j.voided_at IS NULL AND j.posted_at IS NOT NULL) FROM counts WHERE id=$1`, recon, account)
	return e
}
