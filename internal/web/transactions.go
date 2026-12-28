package web

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func createOnce(ctx context.Context, tx pgx.Tx, in posting, user, key string, manual bool) (string, int, error) {
	if key != "" {
		if len(key) > 100 {
			return "", 400, invalid
		}
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "retry:"+key); e != nil {
			return "", 400, e
		}
		var existing, owner string
		err := tx.QueryRow(ctx, "SELECT id::text,coalesce(created_by,'') FROM transactions WHERE idempotency_key=$1", key).Scan(&existing, &owner)
		if err == nil {
			if owner != user {
				return "", 409, conflict
			}
			return existing, 200, nil
		}
		if err != pgx.ErrNoRows {
			return "", 400, err
		}
	}
	id, e := createJournal(ctx, tx, in, user, key, manual)
	if e == nil && !manual {
		e = postJournal(ctx, tx, id, user)
	}
	return id, 201, e
}

func changeJournal(ctx context.Context, tx pgx.Tx, id, user, action string, r *http.Request) error {
	var in posting
	var status string
	var amount string
	if err := tx.QueryRow(ctx, `SELECT status,transaction_date::text,id_journal_template::text,amount::text,description FROM transactions WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&status, &in.TransactionDate, &in.TemplateID, &amount, &in.Description); err != nil {
		return conflict
	}
	if err := openPeriod(ctx, tx, in.TransactionDate); err != nil {
		return err
	}
	if action == "void" {
		var linked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM transactions t WHERE t.id=$1 AND (t.source_document_type IN ('SETTLEMENT','SETTLEMENT_REVERSAL') OR EXISTS(SELECT FROM balaka_accruals a WHERE a.document_id=t.source_document_id AND upper(a.kind)=t.source_document_type)))`, id).Scan(&linked); err != nil || linked {
			return conflict
		}
		if status != "POSTED" {
			return correctionConflict("Only posted transactions can be voided")
		}
		var v struct{ Reason, Notes string }
		if r.URL.Path == "/transactions/"+id+"/void" {
			v.Reason, v.Notes = r.PostForm.Get("reason"), r.PostForm.Get("notes")
		} else if !decode(r, &v) {
			return invalid
		}
		if strings.TrimSpace(v.Reason) == "" {
			return invalid
		}
		if err := reversePostedEntries(ctx, tx, id, in.TransactionDate[:4], user, v.Reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE transactions SET status='VOID',void_reason=$2,void_notes=$3,voided_at=now(),voided_by=$4,row_version=row_version+1 WHERE id=$1`, id, v.Reason, v.Notes, user); err != nil {
			return err
		}
		return nil
	}
	if status != "DRAFT" {
		if action == "delete" {
			return correctionConflict("Only draft transactions can be deleted")
		}
		return correctionConflict("Only draft transactions can be updated: " + status)
	}
	if action == "delete" {
		if r != nil && strings.HasPrefix(r.URL.Path, "/api/transactions/") {
			for _, sql := range []string{"UPDATE draft_transactions SET id_transaction=NULL WHERE id_transaction=$1", "DELETE FROM journal_entries WHERE id_transaction=$1", "DELETE FROM transactions WHERE id=$1 AND status='DRAFT'"} {
				if _, e := tx.Exec(ctx, sql, id); e != nil {
					return e
				}
			}
			return nil
		}
		if _, err := tx.Exec(ctx, "UPDATE journal_entries SET deleted_at=now() WHERE id_transaction=$1", id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE transactions SET deleted_at=now(),updated_by=$2 WHERE id=$1", id, user)
		return err
	}
	in.Amount = json.Number(amount)
	oldTemplate := in.TemplateID
	patch := struct {
		*posting
		ReferenceNumber, Notes *string
		TagIDs                 []string
		AccountMappings        map[string]string
	}{posting: &in}
	if !decode(r, &patch) || strings.TrimSpace(in.Description) == "" {
		return invalid
	}
	if r.URL.Path != "/transactions/api/"+id {
		if err := checkDraftDate(in.TransactionDate); err != nil {
			return err
		}
	} else if err := resolveMappings(ctx, tx, &in, patch.AccountMappings); err != nil {
		return err
	}
	if err := openPeriod(ctx, tx, in.TransactionDate); err != nil {
		return err
	}
	if err := replaceDraftTags(ctx, tx, id, patch.TagIDs); err != nil {
		return err
	}
	if patch.ReferenceNumber != nil || patch.Notes != nil {
		if err := saveTransactionNotes(ctx, tx, id, patch.ReferenceNumber, patch.Notes); err != nil {
			return err
		}
	}
	// Manual journals already have explicit lines. A description or date
	// correction must not rebuild them from an empty template.
	var manual bool
	if err := tx.QueryRow(ctx, "SELECT template_name='Jurnal Manual' FROM journal_templates WHERE id=$1", oldTemplate).Scan(&manual); err != nil {
		return err
	}
	if manual {
		if in.TemplateID != oldTemplate || in.AccountSlots != nil || in.Variables != nil || in.Lines != nil || !dec(in.Amount.String()).Equal(dec(amount)) {
			return invalid
		}
		_, err := tx.Exec(ctx, "UPDATE transactions SET description=$2,transaction_date=$3::text::date,updated_by=$4,row_version=row_version+1 WHERE id=$1", id, in.Description, in.TransactionDate, user)
		return err
	}
	if in.TemplateID == oldTemplate {
		if err := loadDraftInputs(ctx, tx, id, &in); err != nil {
			return err
		}
	}
	if err := validateDraftInputs(ctx, tx, in); err != nil {
		return err
	}
	in.Lines = nil
	if _, err := tx.Exec(ctx, "UPDATE transactions SET description=$2,amount=$3::text::numeric,transaction_date=$4::text::date,id_journal_template=$5,row_version=row_version+1,updated_by=$6 WHERE id=$1", id, in.Description, in.Amount.String(), in.TransactionDate, in.TemplateID, user); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM journal_entries WHERE id_transaction=$1", "DELETE FROM transaction_account_mappings WHERE id_transaction=$1", "DELETE FROM transaction_variables WHERE id_transaction=$1"} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	_, err := saveLines(ctx, tx, id, user, in)
	return err
}

func draftChange(path, method string) bool {
	return method == "PATCH" && uuidPath.MatchString(path) || method == "POST" && strings.HasSuffix(path, "/approve") && uuidPath.MatchString(strings.TrimSuffix(path, "/approve"))
}
func (s *Server) convert(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/drafts/"), "/approve")
	approve := r.Method == "POST"
	if approve && !security.Can(roles, "DRAFT_APPROVE") {
		problem(w, 403, "forbidden")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		problem(w, 500, "database")
		return
	}
	defer tx.Rollback(ctx)
	var in posting
	out := obj{"draftId": id}
	if approve {
		if !decode(r, &in) {
			problem(w, 400, "invalid_request")
			return
		}
		var transaction string
		transaction, err = approveReceiptDraft(ctx, tx, id, user, in)
		if errors.Is(err, errDraftProcessed) || errors.Is(err, pgx.ErrNoRows) {
			problem(w, 409, "conflict")
			return
		}
		out["transactionId"] = transaction
		out["status"] = "APPROVED"
	} else {
		in, state, e := lockReceiptDraft(ctx, tx, id)
		if e != nil {
			problem(w, 409, "conflict")
			return
		}
		if state != "PENDING" {
			respond(w, 409, obj{"error": "CONFLICT", "message": "Only pending drafts can be updated: " + state})
			return
		}
		patch := receiptPatch{MerchantName: in.Description, SuggestedTemplateID: in.TemplateID, Amount: in.Amount}
		if !decode(r, &patch) || !money.MatchString(patch.Amount.String()) || strings.Trim(patch.Amount.String(), "0.") == "" || strings.TrimSpace(patch.MerchantName) == "" {
			problem(w, 400, "invalid_request")
			return
		}
		err = updateReceiptDraft(ctx, tx, id, patch)
		if err == nil && patch.SuggestedTemplateID != "" {
			var name string
			err = tx.QueryRow(ctx, "SELECT template_name FROM journal_templates WHERE id=$1 AND deleted_at IS NULL", patch.SuggestedTemplateID).Scan(&name)
			out["suggestedTemplate"] = obj{"id": patch.SuggestedTemplateID, "name": name}
		}
		out["merchant"] = patch.MerchantName
		out["amount"] = patch.Amount
		out["status"] = "PENDING"
	}
	if err != nil || tx.Commit(ctx) != nil {
		problem(w, 400, "invalid_draft")
		return
	}
	respond(w, 200, out)
}
