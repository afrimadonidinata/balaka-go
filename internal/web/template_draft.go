package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type correctionError struct {
	status        int
	code, message string
}

func (e *correctionError) Error() string { return e.message }
func (e *correctionError) write(w http.ResponseWriter) {
	respond(w, e.status, obj{"error": e.code, "message": e.message})
}
func correctionConflict(msg string) error { return &correctionError{409, "CONFLICT", msg} }
func checkDraftDate(date string) error {
	d, e := time.Parse(time.DateOnly, date)
	if e != nil {
		return invalid
	}
	if d.Format(time.DateOnly) > time.Now().Format(time.DateOnly) {
		return &correctionError{400, "INVALID_REQUEST", "Transaction date cannot be in the future"}
	}
	return nil
}

// A template draft can lack account selections until posting. Store only
// its inputs so corrections and previews never leave stale journal rows.
func createTemplateDraft(ctx context.Context, tx pgx.Tx, in posting, user string) (string, error) {
	if err := checkDraftDate(in.TransactionDate); err != nil {
		return "", err
	}
	return insertTemplateDraft(ctx, tx, in, user)
}
func insertTemplateDraft(ctx context.Context, tx pgx.Tx, in posting, user string) (string, error) {
	return storeTemplateDraft(ctx, tx, in, user, false)
}
func storeTemplateDraft(ctx context.Context, tx pgx.Tx, in posting, user string, webDraft bool) (string, error) {
	if strings.TrimSpace(in.Description) == "" {
		return "", invalid
	}
	if err := checkPeriod(ctx, tx, in.TransactionDate, webDraft); err != nil {
		return "", err
	}
	if err := validateDraftInputs(ctx, tx, in); err != nil {
		return "", err
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description,created_by)
 VALUES(gen_random_uuid(),$1::text::date,$2,$3::text::numeric,$4,$5) RETURNING id::text`, in.TransactionDate, in.TemplateID, in.Amount.String(), in.Description, user).Scan(&id)
	if err != nil {
		return "", err
	}
	in.Lines = nil
	if _, err = saveLines(ctx, tx, id, user, in); err != nil {
		return "", err
	}
	return id, recordTemplateUsage(ctx, tx, in.TemplateID)
}
func validateDraftInputs(ctx context.Context, tx pgx.Tx, in posting) error {
	if !money.MatchString(in.Amount.String()) || strings.Trim(in.Amount.String(), "0.") == "" {
		return invalid
	}
	var locked string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM journal_templates WHERE id=$1 AND active AND is_current_version AND deleted_at IS NULL FOR NO KEY UPDATE`, in.TemplateID).Scan(&locked); err != nil {
		return invalid
	}
	for _, v := range in.Variables {
		if !money.MatchString(v.String()) {
			return invalid
		}
	}
	for hint, account := range in.AccountSlots {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM journal_template_lines WHERE id_journal_template=$1 AND account_hint=$2 AND id_account IS NULL AND deleted_at IS NULL)
 AND EXISTS(SELECT FROM chart_of_accounts WHERE id=$3 AND active AND NOT is_header AND deleted_at IS NULL)`, in.TemplateID, hint, account).Scan(&ok); err != nil || !ok {
			return invalid
		}
	}
	return nil
}
func loadDraftInputs(ctx context.Context, tx pgx.Tx, id string, in *posting) error {
	var slots map[string]string
	var vars map[string]json.Number
	err := tx.QueryRow(ctx, `SELECT
 (SELECT coalesce(json_object_agg(l.account_hint,a.id_account::text),'{}') FROM transaction_account_mappings a JOIN journal_template_lines l ON l.id=a.id_template_line WHERE a.id_transaction=t.id AND l.account_hint IS NOT NULL),
 (SELECT coalesce(json_object_agg(variable_name,variable_value),'{}') FROM transaction_variables WHERE id_transaction=t.id) FROM transactions t WHERE t.id=$1 AND t.deleted_at IS NULL`, id).Scan(&slots, &vars)
	if in.AccountSlots == nil {
		in.AccountSlots = slots
	}
	if in.Variables == nil {
		in.Variables = vars
	}
	return err
}
func draftLines(ctx context.Context, tx pgx.Tx, id string) ([]line, error) {
	var in posting
	var amount string
	if err := tx.QueryRow(ctx, "SELECT id_journal_template::text,amount::text FROM transactions WHERE id=$1 AND status='DRAFT' AND deleted_at IS NULL", id).Scan(&in.TemplateID, &amount); err != nil {
		return nil, err
	}
	in.Amount = json.Number(amount)
	if err := loadDraftInputs(ctx, tx, id, &in); err != nil {
		return nil, err
	}
	if err := expand(ctx, tx, &in); err != nil {
		return nil, err
	}
	return in.Lines, nil
}
func journalPreview(ctx context.Context, tx pgx.Tx, id string) (obj, error) {
	out, err := journalView(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	entries := out["entries"].([]obj)
	var debit, credit string
	if len(entries) == 0 {
		lines, e := draftLines(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		debit, err = totals(lines)
		if err != nil {
			return nil, err
		}
		credit = debit
		for _, l := range lines {
			var code, name string
			if e = tx.QueryRow(ctx, "SELECT account_code,account_name FROM chart_of_accounts WHERE id=$1 AND active AND NOT is_header AND deleted_at IS NULL", l.AccountID).Scan(&code, &name); e != nil {
				return nil, e
			}
			entries = append(entries, obj{"accountCode": code, "accountName": name, "debitAmount": json.Number(dec(l.Debit.String()).String()), "creditAmount": json.Number(dec(l.Credit.String()).String())})
		}
	} else {
		err = tx.QueryRow(ctx, "SELECT sum(debit_amount)::text,sum(credit_amount)::text FROM journal_entries WHERE id_transaction=$1 AND deleted_at IS NULL", id).Scan(&debit, &credit)
		if err != nil {
			return nil, err
		}
	}
	out["entries"], out["journalEntries"] = entries, entries
	out["valid"], out["errors"] = dec(debit).IsPositive() && dec(debit).Equal(dec(credit)), []string{}
	out["totalDebit"], out["totalCredit"] = json.Number(debit), json.Number(credit)
	return out, nil
}
