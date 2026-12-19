package web

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
	"time"
)

func init() {
	const scope = "bank-recon:write"
	const prefix = "/api/bank-reconciliation/"
	const match = "BANK_RECONCILIATION_MATCH"
	registerEndpoint("POST "+prefix+"statements/import", scope, "BANK_RECONCILIATION_IMPORT", importStatement)
	registerEndpoint("POST "+prefix+"reconciliations", scope, match, insertRow(`INSERT INTO bank_reconciliations(id,id_bank_account,id_bank_statement,period_start,period_end,status,total_statement_items,bank_balance,created_by)
 SELECT gen_random_uuid(),id_bank_account,id,statement_period_start,statement_period_end,'IN_PROGRESS',total_items,closing_balance,@actor FROM bank_statements WHERE id=@bankStatementId::uuid AND deleted_at IS NULL AND NOT EXISTS(SELECT FROM bank_reconciliations WHERE id_bank_statement=@bankStatementId::uuid AND deleted_at IS NULL)`))
	for _, action := range []string{"auto-match", "match", "mark-bank-only", "mark-book-only", "items/{child}", "create-transaction", "complete"} {
		method, p := "POST ", match
		if action == "items/{child}" {
			method = "DELETE "
		}
		if action == "complete" {
			p = "BANK_RECONCILIATION_COMPLETE"
		}
		registerEndpoint(method+prefix+"reconciliations/{id}/"+action, scope, p, perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error { return updateMatches(ctx, tx, a, action) }))
	}
}
func importStatement(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
	raw, name, e := uploaded(a)
	if e != nil {
		return nil, e
	}
	r := a["request"].(*http.Request)
	for _, key := range []string{"bankAccountId", "parserConfigId", "periodStart", "periodEnd"} {
		a[key] = r.PostFormValue(key)
	}
	var date, desc, debit, credit, skip int
	var format, delimiter string
	if e = tx.QueryRow(ctx, `SELECT date_column,description_column,debit_column,credit_column,skip_header_rows,date_format,delimiter FROM bank_statement_parser_configs WHERE id=$1 AND active AND deleted_at IS NULL`, a["parserConfigId"]).Scan(&date, &desc, &debit, &credit, &skip, &format, &delimiter); e != nil {
		return nil, e
	}
	reader := csv.NewReader(strings.NewReader(string(raw)))
	if len(delimiter) != 1 || min(date, desc, debit, credit, skip) < 0 {
		return nil, invalid
	}
	reader.Comma = rune(delimiter[0])
	rows, e := reader.ReadAll()
	if e != nil || len(rows) <= skip || len(rows[0]) <= max(date, desc, debit, credit) {
		return nil, invalid
	}
	a["name"] = name
	saved, e := insertRow(`INSERT INTO bank_statements(id,id_bank_account,id_parser_config,statement_period_start,statement_period_end,original_filename,imported_at,imported_by)
 SELECT gen_random_uuid(),id,@parserConfigId::uuid,@periodStart::date,@periodEnd::date,@name,now(),@actor FROM company_bank_accounts WHERE id=@bankAccountId::uuid AND active`)(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	a["statement"] = saved.(createdRow).ID
	layout := strings.NewReplacer("yyyy", "2006", "MM", "01", "dd", "02").Replace(format)
	for n, row := range rows[skip:] {
		dt, e := time.Parse(layout, row[date])
		if e != nil {
			return nil, invalid
		}
		d, c := row[debit], row[credit]
		if d == "" {
			d = "0"
		}
		if c == "" {
			c = "0"
		}
		if !money.MatchString(d) || !money.MatchString(c) || dec(d).IsZero() == dec(c).IsZero() {
			return nil, invalid
		}
		a["n"], a["dt"], a["desc"], a["d"], a["c"] = n+1, dt.Format(time.DateOnly), row[desc], d, c
		if e = execute(`INSERT INTO bank_statement_items(id_bank_statement,line_number,transaction_date,description,debit_amount,credit_amount) SELECT @statement::uuid,@n::int,@dt::date,@desc,@d::numeric,@c::numeric WHERE @dt::date BETWEEN @periodStart::date AND @periodEnd::date`)(ctx, tx, a); e != nil {
			return nil, e
		}
	}
	return saved, execute(`UPDATE bank_statements SET total_items=n,total_debit=d,total_credit=c FROM (SELECT count(*) n,sum(debit_amount) d,sum(credit_amount) c FROM bank_statement_items WHERE id_bank_statement=@statement::uuid) sums WHERE id=@statement::uuid`)(ctx, tx, a)
}

func updateMatches(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs, action string) error {
	var statement, account string
	id, user := value(a, "id"), value(a, "actor")
	e := tx.QueryRow(ctx, `SELECT r.id_bank_statement::text,b.id_account::text FROM bank_reconciliations r JOIN company_bank_accounts b ON b.id=r.id_bank_account WHERE r.id=$1 AND r.status='IN_PROGRESS' AND r.deleted_at IS NULL FOR UPDATE OF r`, id).Scan(&statement, &account)
	if e != nil {
		return e
	}
	switch action {
	case "auto-match":
		var has bool
		if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM reconciliation_items WHERE id_reconciliation=$1)", id).Scan(&has); e != nil {
			return e
		}
		if has {
			return conflict
		}
		return matchStatement(ctx, tx, statement, account, id, user)
	case "complete":
		return execute(`UPDATE bank_reconciliations SET status='COMPLETED',completed_at=now(),completed_by=@actor WHERE id=@id::uuid AND total_statement_items=matched_count AND unmatched_book_count=0 AND unmatched_bank_count=0 AND matched_count>0`)(ctx, tx, a)
	case "items/{child}":
		var item *string
		if e = tx.QueryRow(ctx, "DELETE FROM reconciliation_items WHERE id_reconciliation=$1 AND id=$2 RETURNING id_statement_item::text", id, a["child"]).Scan(&item); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "UPDATE bank_statement_items SET match_status='UNMATCHED',match_type=NULL,id_matched_transaction=NULL,matched_at=NULL,matched_by=NULL WHERE id=$1", item)
	default:
		if action == "mark-book-only" {
			a["statementItemId"] = nil
		} else {
			var dt, amount, desc string
			if e = tx.QueryRow(ctx, `SELECT transaction_date::text,abs(credit_amount-debit_amount)::text,coalesce(description,'Mutasi bank') FROM bank_statement_items WHERE id=$1 AND id_bank_statement=$2 FOR UPDATE`, a["statementItemId"], statement).Scan(&dt, &amount, &desc); e != nil {
				return e
			}
			if action == "create-transaction" {
				trx, err := createJournal(ctx, tx, posting{TransactionDate: dt, Amount: json.Number(amount), Description: desc, TemplateID: value(a, "templateId")}, user, "", false)
				if err != nil {
					return err
				}
				if err = postJournal(ctx, tx, trx, user); err != nil {
					return err
				}
				a["transactionId"] = trx
			}
		}
		if action == "mark-bank-only" {
			a["transactionId"] = nil
		} else {
			var ok bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM transactions t JOIN journal_entries j ON j.id_transaction=t.id JOIN bank_reconciliations r ON r.id=$3 WHERE t.id=$1 AND j.id_account=$2 AND t.status='POSTED' AND t.deleted_at IS NULL AND j.deleted_at IS NULL AND t.transaction_date BETWEEN r.period_start AND r.period_end)`, a["transactionId"], account, id).Scan(&ok); e != nil {
				return e
			}
			if !ok {
				return invalid
			}
		}
		e = execute(`INSERT INTO reconciliation_items(id_reconciliation,id_statement_item,id_transaction,match_status,match_type)
 SELECT @id::uuid,@statementItemId::uuid,@transactionId::uuid,CASE WHEN @statementItemId::uuid IS NULL THEN 'BOOK_ONLY' WHEN @transactionId::uuid IS NULL THEN 'BANK_ONLY' ELSE 'MATCHED' END,'MANUAL'
 WHERE NOT EXISTS(SELECT FROM reconciliation_items WHERE id_reconciliation=@id::uuid AND (id_transaction=@transactionId::uuid OR id_statement_item=@statementItemId::uuid))`)(ctx, tx, a)
	}
	if e != nil {
		return e
	}
	return refreshMatches(ctx, tx, id, account, user)
}
