package web

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkDraftIntegration(t *testing.T, db *pgxpool.Pool) {
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, "DELETE FROM draft_transactions"); err != nil {
		t.Fatal(err)
	}
	var today string
	if err = tx.QueryRow(ctx, "SELECT current_date::text").Scan(&today); err != nil {
		t.Fatal(err)
	}
	save := func(merchant, amount, user, status string) string {
		t.Helper()
		confidence := 1.0
		data, e := saveReceiptDraft(ctx, tx, "MANUAL", user, receiptDraft{Merchant: merchant, Amount: json.Number(amount), TransactionDate: today, Currency: "IDR", Confidence: &confidence})
		if e != nil {
			t.Fatal(e)
		}
		var row struct{ DraftID, Merchant string }
		if e = json.Unmarshal(data, &row); e != nil || row.DraftID == "" || row.Merchant != merchant {
			t.Fatalf("save %s: %s (%v)", merchant, data, e)
		}
		if status != "PENDING" {
			if _, e = tx.Exec(ctx, "UPDATE draft_transactions SET status=$2 WHERE id=$1", row.DraftID, status); e != nil {
				t.Fatal(e)
			}
		}
		return row.DraftID
	}
	user := "testuser"
	id := save("Test Merchant", "100000", user, "PENDING")
	data, err := findReceiptDraft(ctx, tx, id)
	if err != nil {
		t.Fatal(err)
	}
	var found obj
	if err = json.Unmarshal(data, &found); err != nil || found["merchant"] != "Test Merchant" || found["draftId"] != id {
		t.Fatal(found, err)
	}
	missing := func(t *testing.T, tx pgx.Tx, id string) {
		t.Helper()
		if _, e := findReceiptDraft(ctx, tx, id); !errors.Is(e, pgx.ErrNoRows) || !strings.Contains(e.Error(), "Draft not found") {
			t.Fatal(id, e)
		}
	}
	missing(t, tx, "00000000-0000-4000-8000-000000000001")
	other := save("New Merchant", "250000", "anotheruser", "PENDING")
	approved := save("Approved Merchant", "500000", user, "APPROVED")
	rejected := save("Rejected Merchant", "750000", user, "REJECTED")
	// Roll back each subtest to the same four receipts, including after SQL errors.
	run := func(name string, check func(*testing.T, pgx.Tx)) {
		t.Run(name, func(t *testing.T) {
			nested, e := tx.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer nested.Rollback(context.Background())
			check(t, nested)
		})
	}
	for _, tc := range []struct {
		name, status string
		creator      *string
		ids          []string
	}{
		{"all", "", nil, []string{id, other, approved, rejected}},
		{"pending", "PENDING", nil, []string{id, other}},
		{"approved", "APPROVED", nil, []string{approved}},
		{"rejected", "REJECTED", nil, []string{rejected}},
		{"byUser", "", &user, []string{id, approved, rejected}},
		{"pendingByUser", "PENDING", &user, []string{id}},
	} {
		run(tc.name, func(t *testing.T, tx pgx.Tx) {
			filter := draftFilter{Status: tc.status, Creator: tc.creator}
			rows, e := filter.page(ctx, tx, 0, 10)
			if e != nil {
				t.Fatal(e)
			}
			count, e := filter.count(ctx, tx)
			if e != nil || count != int64(len(tc.ids)) || len(rows) != len(tc.ids) {
				t.Fatal(rows, count, e)
			}
			want := map[string]bool{}
			for _, key := range tc.ids {
				want[key] = true
			}
			for _, row := range rows {
				key := row["id"].(string)
				if !want[key] || tc.status != "" && row["status"] != tc.status {
					t.Fatal(row)
				}
				delete(want, key)
			}
		})
	}
	run("suggestedTemplate", func(t *testing.T, tx pgx.Tx) {
		const name = "Pendapatan Jasa Konsultasi"
		var template string
		if e := tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name=$1 AND is_current_version", name).Scan(&template); e != nil {
			t.Fatal(e)
		}
		in, state, e := lockReceiptDraft(ctx, tx, id)
		if e != nil || state != "PENDING" {
			t.Fatal(state, e)
		}
		if e = updateReceiptDraft(ctx, tx, id, receiptPatch{MerchantName: in.Description, Amount: in.Amount, SuggestedTemplateID: template}); e != nil {
			t.Fatal(e)
		}
		var got, title string
		e = tx.QueryRow(ctx, "SELECT j.id::text,j.template_name FROM draft_transactions d JOIN journal_templates j ON j.id=d.id_suggested_template WHERE d.id=$1", id).Scan(&got, &title)
		if e != nil || got != template || title != name {
			t.Fatal(got, title, e)
		}
	})
	run("protectApproved", func(t *testing.T, tx pgx.Tx) {
		if e := deleteReceiptDraft(ctx, tx, approved); !errors.Is(e, errDeleteProcessed) {
			t.Fatal(e)
		}
		if e := rejectReceiptDraft(ctx, tx, approved, "admin", "reason"); !errors.Is(e, errDraftProcessed) {
			t.Fatal(e)
		}
		if _, state, e := lockReceiptDraft(ctx, tx, approved); e != nil || state != "APPROVED" {
			t.Fatal(state, e)
		}
	})
	run("rejectPending", func(t *testing.T, tx pgx.Tx) {
		const reason = "Test rejection reason"
		if e := rejectReceiptDraft(ctx, tx, id, "admin", reason); e != nil {
			t.Fatal(e)
		}
		var ok bool
		if e := tx.QueryRow(ctx, "SELECT status='REJECTED' AND rejection_reason=$2 AND processed_by='admin' FROM draft_transactions WHERE id=$1", id, reason).Scan(&ok); e != nil || !ok {
			t.Fatal("rejection not persisted", e)
		}
	})
	run("deletePending", func(t *testing.T, tx pgx.Tx) {
		if e := deleteReceiptDraft(ctx, tx, other); e != nil {
			t.Fatal(e)
		}
		missing(t, tx, other)
	})
}
