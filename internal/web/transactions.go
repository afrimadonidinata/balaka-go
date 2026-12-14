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
			return conflict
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
		return conflict
	}
	if action == "delete" {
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
	if err := openPeriod(ctx, tx, in.TransactionDate); err != nil {
		return err
	}
	if in.AccountSlots == nil && in.TemplateID == oldTemplate {
		if err := tx.QueryRow(ctx, `SELECT coalesce(json_object_agg(l.account_hint,a.id_account::text),'{}') FROM transaction_account_mappings a JOIN journal_template_lines l ON l.id=a.id_template_line WHERE a.id_transaction=$1 AND l.account_hint IS NOT NULL`, id).Scan(&in.AccountSlots); err != nil {
			return err
		}
	}
	if err := expand(ctx, tx, &in); err != nil {
		return err
	}
	if _, err := totals(in.Lines); err != nil {
		return err
	}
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
	if tx.QueryRow(ctx, `SELECT transaction_date::text,amount::text,coalesce(merchant_name,''),coalesce(id_suggested_template::text,'') FROM draft_transactions WHERE id=$1 AND status='PENDING' FOR UPDATE`, id).Scan(&in.TransactionDate, &amount, &in.Description, &in.TemplateID) != nil {
		problem(w, 409, "conflict")
		return
	}
	in.Amount = json.Number(amount)
	out := obj{"draftId": id}
	if approve {
		if !decode(r, &in) {
			problem(w, 400, "invalid_request")
			return
		}
		var transaction string
		transaction, err = createJournal(ctx, tx, in, user, "", false)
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
		_, err = tx.Exec(ctx, `UPDATE draft_transactions SET merchant_name=$2,amount=$3::text::numeric,id_suggested_template=nullif($4,'')::uuid,metadata=coalesce(metadata,'{}')||jsonb_strip_nulls(jsonb_build_object('description',$5::text)) WHERE id=$1`, id, patch.MerchantName, patch.Amount.String(), patch.SuggestedTemplateID, patch.Description)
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
