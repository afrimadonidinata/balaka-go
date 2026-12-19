package web

import (
	"context"
	"encoding/json"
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
		if status != "POSTED" {
			return correctionConflict("Only posted transactions can be voided")
		}
		var v struct{ Reason, Notes string }
		if !decode(r, &v) || v.Reason == "" {
			return invalid
		}
		if _, err := tx.Exec(ctx, `UPDATE transactions SET status='VOID',void_reason=$2,void_notes=$3,voided_at=now(),voided_by=$4,row_version=row_version+1 WHERE id=$1`, id, v.Reason, v.Notes, user); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE journal_entries SET voided_at=now(),void_reason=$2 WHERE id_transaction=$1", id, v.Reason)
		return err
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
	if !decode(r, &in) || strings.TrimSpace(in.Description) == "" {
		return invalid
	}
	if err := checkDraftDate(in.TransactionDate); err != nil {
		return err
	}
	if err := openPeriod(ctx, tx, in.TransactionDate); err != nil {
		return err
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
	var amount string
	var in posting
	var state string
	if tx.QueryRow(ctx, `SELECT status,transaction_date::text,amount::text,coalesce(merchant_name,''),coalesce(id_suggested_template::text,'') FROM draft_transactions WHERE id=$1 FOR UPDATE`, id).Scan(&state, &in.TransactionDate, &amount, &in.Description, &in.TemplateID) != nil {
		problem(w, 409, "conflict")
		return
	}
	in.Amount = json.Number(amount)
	if state != "PENDING" {
		if approve {
			problem(w, 409, "conflict")
		} else {
			respond(w, 409, obj{"error": "CONFLICT", "message": "Only pending drafts can be updated: " + state})
		}
		return
	}
	out := obj{"draftId": id}
	if approve {
		if !decode(r, &in) {
			problem(w, 400, "invalid_request")
			return
		}
		var transaction string
		transaction, err = createTemplateDraft(ctx, tx, in, user)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE draft_transactions SET status='APPROVED',processed_at=now(),processed_by=$2,id_transaction=$3 WHERE id=$1`, id, user, transaction)
		}
		out["transactionId"] = transaction
		out["status"] = "APPROVED"
	} else {
		patch := struct {
			MerchantName, SuggestedTemplateID string
			Amount                            json.Number
			Description                       *string
		}{in.Description, in.TemplateID, in.Amount, nil}
		if !decode(r, &patch) || !money.MatchString(patch.Amount.String()) || strings.Trim(patch.Amount.String(), "0.") == "" || strings.TrimSpace(patch.MerchantName) == "" {
			problem(w, 400, "invalid_request")
			return
		}
		_, err = tx.Exec(ctx, `UPDATE draft_transactions SET merchant_name=$2,amount=$3::text::numeric,raw_ocr_text=coalesce($5::text,raw_ocr_text),id_suggested_template=nullif($4,'')::uuid,metadata=coalesce(metadata,'{}')||jsonb_strip_nulls(jsonb_build_object('description',$5::text)) WHERE id=$1`, id, patch.MerchantName, patch.Amount.String(), patch.SuggestedTemplateID, patch.Description)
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
