package web

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

func reconciliationDraft(ctx context.Context, tx pgx.Tx, template, date string, amount json.Number, description, user string) (string, error) {
	return insertTemplateDraft(ctx, tx, posting{TransactionDate: date, Amount: amount, Description: description, TemplateID: template}, user)
}
func saveSessionDraft(ctx context.Context, tx pgx.Tx, in sessionDraft, user string) (string, error) {
	id, e := storeTemplateDraft(ctx, tx, in.posting, user, true)
	if e != nil {
		return "", e
	}
	if e = replaceDraftTags(ctx, tx, id, in.TagIDs); e != nil {
		return "", e
	}
	_, e = tx.Exec(ctx, `UPDATE transactions SET reference_number=nullif($2,''),notes=nullif($3,''),id_project=nullif($4,'')::uuid WHERE id=$1`, id, in.ReferenceNumber, in.Notes, in.ProjectID)
	return id, e
}
func saveTransactionNotes(ctx context.Context, tx pgx.Tx, id string, reference, notes *string) error {
	tag, e := tx.Exec(ctx, `UPDATE transactions SET reference_number=coalesce($2,reference_number),notes=coalesce($3,notes) WHERE id=$1 AND status='DRAFT' AND deleted_at IS NULL`, id, reference, notes)
	if e == nil && tag.RowsAffected() != 1 {
		return conflict
	}
	return e
}

// The caller locks the posted transaction and checks the fiscal period.
// Keep the original audit trail and append one opposite line per original.
func reversePostedEntries(ctx context.Context, tx pgx.Tx, id, year, user, reason string) error {
	var payroll bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM benefit_in_kind WHERE id_transaction=$1 AND id_payroll_detail IS NOT NULL)", id).Scan(&payroll); err != nil {
		return err
	}
	if payroll {
		return correctionConflict("Transaksi memuat natura yang sudah masuk payroll.")
	}
	prefix, err := nextJournalPrefix(ctx, tx, year)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH originals AS (
 UPDATE journal_entries SET voided_at=now(),void_reason=$2
 WHERE id_transaction=$1 AND deleted_at IS NULL AND voided_at IS NULL AND NOT is_reversal
 RETURNING id,id_account,id_project,line_order,debit_amount,credit_amount
 ), numbered AS (
 SELECT *,row_number() OVER (ORDER BY line_order) n FROM originals
 )
 INSERT INTO journal_entries(id,id_transaction,id_account,id_project,line_order,journal_number,
 debit_amount,credit_amount,is_reversal,id_reversed_entry,created_by)
 SELECT gen_random_uuid(),$1,id_account,id_project,
 (SELECT max(line_order) FROM journal_entries WHERE id_transaction=$1)+n,
 $3::text||'-'||CASE WHEN n<10 THEN '0' ELSE '' END||n,
 credit_amount,debit_amount,true,id,$4 FROM numbered`, id, reason, prefix, user)
	return err
}

func findTransactions(ctx context.Context, db queryer, q url.Values, search string, page, size int) ([]obj, int64, error) {
	args := []any{q.Get("tag"), q.Get("status"), q.Get("category"), strings.TrimSpace(search), q.Get("startDate"), q.Get("endDate"), q.Get("projectCode"), q.Get("templateId"), q.Get("projectId"), q.Get("tagId")}
	var total int64
	if err := db.QueryRow(ctx, "SELECT count(*)"+transactionFilter, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := list(ctx, db, `SELECT t.id,t.transaction_number "transactionNumber",t.transaction_date "transactionDate",t.description,t.status,t.amount,t.amount::text exact,j.category,labels`+transactionFilter+` ORDER BY t.transaction_date DESC,t.created_at DESC,t.id LIMIT $11 OFFSET $12`, append(args, size, int64(page)*int64(size))...)
	return rows, total, err
}

const transactionFilter = ` FROM transactions t JOIN journal_templates j ON j.id=t.id_journal_template
 LEFT JOIN projects p ON p.id=t.id_project
 LEFT JOIN LATERAL (SELECT string_agg(code,', ' ORDER BY code) labels,array_agg(code) codes FROM tags a JOIN transaction_tags b ON a.id=b.id_tag WHERE b.id_transaction=t.id) l ON true
 WHERE t.deleted_at IS NULL AND ($1='' OR upper($1)=ANY(codes))
 AND ($2='' OR t.status=$2) AND ($3='' OR j.category=$3)
 AND ($4='' OR strpos(lower(concat_ws(' ',t.description,t.transaction_number,t.reference_number)),lower($4))>0)
 AND ($5='' OR t.transaction_date>=nullif($5,'')::date) AND ($6='' OR t.transaction_date<=nullif($6,'')::date)
 AND ($7='' OR p.code=$7 OR NOT EXISTS(SELECT FROM projects WHERE code=$7)) AND ($8='' OR j.id::text=$8) AND ($9='' OR t.id_project=nullif($9,'')::uuid)
 AND ($10='' OR EXISTS(SELECT FROM transaction_tags WHERE id_transaction=t.id AND id_tag=nullif($10,'')::uuid))`
