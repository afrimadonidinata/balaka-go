package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A nil creator selects all users. User-facing analysis always supplies
// the authenticated username, including when no rows match.
type draftFilter struct {
	Status  string
	Creator *string
}

const draftWhere = ` FROM draft_transactions WHERE ($1::text='' OR status=$1) AND ($2::text IS NULL OR created_by=$2)`

func (filter draftFilter) page(ctx context.Context, q queryer, page, size int) ([]obj, error) {
	if page < 0 || page > 2147483647 || size < 1 || size > 100 {
		return nil, invalid
	}
	return list(ctx, q, `SELECT id,status,merchant_name "merchantName",amount,transaction_date "transactionDate",source,api_source "apiSource"`+draftWhere+` ORDER BY created_at DESC,id LIMIT $3 OFFSET $4`, filter.Status, filter.Creator, size, int64(page)*int64(size))
}
func (filter draftFilter) count(ctx context.Context, q queryer) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, "SELECT count(*)"+draftWhere, filter.Status, filter.Creator).Scan(&n)
	return n, err
}

const draftFields = `json_build_object('draftId',id,'status',status,'merchant',merchant_name,'amount',amount,'transactionDate',transaction_date,'currency',currency,'source',api_source,
 'confidence',overall_confidence,'needsClarification',coalesce(overall_confidence < 0.85,false),'transactionId',id_transaction,
 'clarificationQuestion',CASE WHEN overall_confidence < 0.85 THEN
 format('Apakah merchant ''%s'' dan jumlah %s sudah benar?',merchant_name,
 CASE WHEN amount IS NULL THEN '-' ELSE coalesce(currency,'IDR')||' '||to_char(amount,'FM999,999,999,999,999,999,990') END) END)`

type receiptDraft struct {
	Merchant, TransactionDate, Currency, Category, Description, Source string
	Amount                                                             json.Number
	Confidence                                                         *float64
	RawText                                                            string
	Items                                                              []string
}

func saveReceiptDraft(ctx context.Context, tx pgx.Tx, source, user string, in receiptDraft) (json.RawMessage, error) {
	if in.Currency == "" {
		in.Currency = "IDR"
	}
	metadata := obj{"category": in.Category, "description": in.Description}
	if len(in.Items) > 0 {
		metadata["items"] = in.Items
	}
	mapping, e := suggestMerchant(ctx, tx, in.Merchant)
	if e != nil {
		return nil, e
	}
	if mapping != "" {
		if _, e = tx.Exec(ctx, "UPDATE merchant_mappings SET match_count=match_count+1,last_used_at=now() WHERE id=$1", mapping); e != nil {
			return nil, e
		}
	}
	var data json.RawMessage
	e = tx.QueryRow(ctx, `INSERT INTO draft_transactions(source,merchant_name,amount,transaction_date,currency,api_source,created_by,overall_confidence,metadata,raw_ocr_text,id_merchant_mapping,id_suggested_template)
 VALUES($11,$1,$2::text::numeric,$3::text::date,$4,$5,$6,$7,$8::jsonb,nullif($9::text,''),nullif($10,'')::uuid,(SELECT id_template FROM merchant_mappings WHERE id::text=$10))
 RETURNING `+draftFields, in.Merchant, in.Amount.String(), in.TransactionDate, in.Currency, in.Source, user, in.Confidence, metadata, in.RawText, mapping, source).Scan(&data)
	return data, e
}
func draftLookupError(id string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("Draft not found: %s: %w", id, err)
	}
	return err
}
func findReceiptDraft(ctx context.Context, q queryer, id string) (json.RawMessage, error) {
	var data json.RawMessage
	e := q.QueryRow(ctx, "SELECT "+draftFields+" FROM draft_transactions WHERE id=$1", id).Scan(&data)
	return data, draftLookupError(id, e)
}

var errDraftProcessed = errors.New("Draft is not pending")
var errDeleteProcessed = errors.New("Only pending drafts can be deleted")

// Lock the row until the state change and any journal creation commit.
func lockReceiptDraft(ctx context.Context, tx pgx.Tx, id string) (posting, string, error) {
	var in posting
	var amount, state string
	e := tx.QueryRow(ctx, `SELECT status,coalesce(transaction_date::text,''),coalesce(amount::text,''),coalesce(merchant_name,''),coalesce(id_suggested_template::text,'') FROM draft_transactions WHERE id=$1 FOR UPDATE`, id).Scan(&state, &in.TransactionDate, &amount, &in.Description, &in.TemplateID)
	in.Amount = json.Number(amount)
	return in, state, draftLookupError(id, e)
}
func approveReceiptDraft(ctx context.Context, tx pgx.Tx, id, user string, in posting) (string, error) {
	return approveReceipt(ctx, tx, id, user, in, false)
}
func approveReceipt(ctx context.Context, tx pgx.Tx, id, user string, in posting, webReview bool) (string, error) {
	defaults, state, e := lockReceiptDraft(ctx, tx, id)
	if e != nil {
		return "", e
	}
	if state != "PENDING" {
		return "", fmt.Errorf("%w: %s", errDraftProcessed, state)
	}
	if in.TemplateID == "" {
		in.TemplateID = defaults.TemplateID
	}
	if in.Description == "" {
		in.Description = defaults.Description
	}
	if in.Amount == "" {
		in.Amount = defaults.Amount
	}
	if in.TransactionDate == "" {
		in.TransactionDate = defaults.TransactionDate
	}
	// Web review preserves the stored receipt date, including planned expenses.
	if webReview {
		in.TransactionDate = defaults.TransactionDate
	} else if e = checkDraftDate(in.TransactionDate); e != nil {
		return "", e
	}
	transaction, e := insertTemplateDraft(ctx, tx, in, user)
	if e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `UPDATE transactions SET reference_number=d.source_reference FROM draft_transactions d WHERE transactions.id=$1 AND d.id=$2 AND d.source_reference IS NOT NULL`, transaction, id); e != nil {
		return "", e
	}
	_, e = tx.Exec(ctx, `UPDATE draft_transactions SET status='APPROVED',processed_at=now(),processed_by=$2,id_transaction=$3 WHERE id=$1`, id, user, transaction)
	return transaction, e
}
func rejectReceiptDraft(ctx context.Context, tx pgx.Tx, id, user, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return invalid
	}
	_, state, e := lockReceiptDraft(ctx, tx, id)
	if e != nil {
		return e
	}
	if state != "PENDING" {
		return fmt.Errorf("%w: %s", errDraftProcessed, state)
	}
	_, e = tx.Exec(ctx, `UPDATE draft_transactions SET status='REJECTED',rejection_reason=$2,processed_at=now(),processed_by=$3 WHERE id=$1`, id, reason, user)
	return e
}
func deleteReceiptDraft(ctx context.Context, tx pgx.Tx, id string) error {
	_, state, e := lockReceiptDraft(ctx, tx, id)
	if e != nil {
		return e
	}
	if state != "PENDING" {
		return errDeleteProcessed
	}
	_, e = tx.Exec(ctx, "DELETE FROM draft_transactions WHERE id=$1", id)
	return e
}

type receiptPatch struct {
	MerchantName, SuggestedTemplateID string
	Amount                            json.Number
	Description, Category             *string
}

func updateReceiptDraft(ctx context.Context, tx pgx.Tx, id string, patch receiptPatch) error {
	_, err := tx.Exec(ctx, `UPDATE draft_transactions SET merchant_name=$2,amount=$3::text::numeric,raw_ocr_text=coalesce($5::text,raw_ocr_text),id_suggested_template=nullif($4,'')::uuid,metadata=coalesce(metadata,'{}')||jsonb_strip_nulls(jsonb_build_object('description',$5::text,'category',$6::text)) WHERE id=$1`, id, patch.MerchantName, patch.Amount.String(), patch.SuggestedTemplateID, patch.Description, patch.Category)
	return err
}
