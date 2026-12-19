package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Use the V904 transactions with the equivalent it-service template and account IDs.
func checkTransactionService(t *testing.T, db *pgxpool.Pool) {
	ctx := t.Context()
	root, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Rollback(context.Background())
	scalar := func(sql string) string {
		t.Helper()
		var v string
		if e := root.QueryRow(ctx, sql).Scan(&v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	tpl := scalar("SELECT id::text FROM journal_templates WHERE template_name='Pendapatan Jasa Konsultasi' AND is_current_version")
	bank := scalar("SELECT id::text FROM chart_of_accounts WHERE account_code='1.1.02'")
	income := scalar("SELECT id::text FROM chart_of_accounts WHERE account_name='Pendapatan Jasa Konsultasi' AND active")
	salary := scalar("SELECT id::text FROM journal_templates WHERE template_name='Bayar Beban Gaji' AND is_current_version")
	project := scalar("INSERT INTO projects(code,name) VALUES('PRJ-TEST-001','Test') RETURNING id::text")
	seed, err := os.ReadFile("testdata/transactions.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.NewReplacer("e0000000-0000-0000-0000-000000000001", tpl, "e0000000-0000-0000-0000-000000000004", salary, "10000000-0000-0000-0000-000000000102", bank, "40000000-0000-0000-0000-000000000101", income).Replace(string(seed))
	if _, err = root.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	const prefix = "a0000000-0000-0000-0000-00000000000"
	const draft, posted, voided, missing = prefix + "1", prefix + "2", prefix + "3", prefix + "9"
	now := time.Now()
	today := now.Format(time.DateOnly)
	run := func(name string, fn func(*testing.T, pgx.Tx)) {
		t.Run(name, func(t *testing.T) {
			tx, e := root.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback(context.Background())
			fn(t, tx)
		})
	}
	input := func(amount string) posting {
		return posting{TemplateID: tpl, TransactionDate: today, Description: "Test Income", Amount: json.Number(amount), AccountSlots: map[string]string{"BANK": bank}}
	}
	change := func(tx pgx.Tx, id, action, body, user string) error {
		return changeJournal(ctx, tx, id, user, action, httptest.NewRequest("POST", "/api/transactions/"+id, strings.NewReader(body)))
	}
	run("find", func(t *testing.T, tx pgx.Tx) {
		for _, tc := range []struct {
			status, search, project string
			count                   int
		}{
			{"", "", "", 4}, {"DRAFT", "", "", 2}, {"POSTED", "", "", 1}, {"VOID", "", "", 1}, {"", "Test Income", "", 2}, {"", "unmatchedXYZ", "", 0}, {"", "", missing, 0},
		} {
			q := url.Values{"status": {tc.status}, "startDate": {"2020-01-01"}, "endDate": {now.AddDate(0, 0, 1).Format(time.DateOnly)}, "projectId": {tc.project}}
			rows, n, e := findTransactions(ctx, tx, q, tc.search, 0, 10)
			if e != nil || n != int64(tc.count) || len(rows) != tc.count {
				t.Fatal(tc, n, rows, e)
			}
			for i, row := range rows {
				if tc.status != "" && row["status"] != tc.status || !strings.Contains(row["description"].(string), tc.search) || i > 0 && rows[i-1]["transactionDate"].(string) < row["transactionDate"].(string) {
					t.Fatal(tc, row)
				}
			}
		}
		row, e := journalView(ctx, tx, draft)
		if e != nil || row["status"] != "DRAFT" || row["transactionNumber"] != "TRX-TEST-0001" || row["amount"] != float64(10000000) {
			t.Fatal(row, e)
		}
		row, e = journalView(ctx, tx, posted)
		if e != nil || len(row["entries"].([]obj)) != 2 {
			t.Fatal(row, e)
		}
		for _, entry := range row["entries"].([]obj) {
			if code, _ := entry["accountCode"].(string); code == "" {
				t.Fatal(entry)
			}
		}
		if _, e = journalView(ctx, tx, missing); !errors.Is(e, pgx.ErrNoRows) || !strings.Contains(e.Error(), "Transaction not found") {
			t.Fatal(e)
		}
		if e = loadDraftInputs(ctx, tx, draft, &posting{}); e != nil {
			t.Fatal(e)
		}
		if e = loadDraftInputs(ctx, tx, missing, &posting{}); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal(e)
		}
	})
	run("create", func(t *testing.T, tx pgx.Tx) {
		for _, amount := range []string{"5000000", "7500000", "3000000", "2000000"} {
			in := sessionDraft{posting: input(amount)}
			switch amount {
			case "5000000":
				in.Variables = map[string]json.Number{"amount": "5000000", "ppnAmount": "550000"}
			case "7500000":
				in.Description = "Test persistence"
				in.ReferenceNumber = "REF-TEST-001"
			case "3000000":
				in.ProjectID = project
			case "2000000":
				in.AccountSlots = map[string]string{}
			}
			id, e := saveSessionDraft(ctx, tx, in, "testuser")
			if e != nil || id == "" {
				t.Fatal(id, e)
			}
			assertTransaction(t, tx, `SELECT status='DRAFT' AND transaction_number IS NULL AND description=$2 AND coalesce(reference_number,'')=$3 AND coalesce(id_project::text,'')=$4 FROM transactions WHERE id=$1`, id, in.Description, in.ReferenceNumber, in.ProjectID)
			var saved posting
			if e = loadDraftInputs(ctx, tx, id, &saved); e != nil || len(saved.Variables) != len(in.Variables) || len(saved.AccountSlots) != len(in.AccountSlots) {
				t.Fatal(saved, e)
			}
			for k, v := range in.Variables {
				if !dec(saved.Variables[k].String()).Equal(dec(v.String())) {
					t.Fatal(saved)
				}
			}
		}
	})
	run("update", func(t *testing.T, tx pgx.Tx) {
		notes := "Updated via saveDirectly"
		if e := saveTransactionNotes(ctx, tx, draft, nil, &notes); e != nil {
			t.Fatal(e)
		}
		assertTransaction(t, tx, "SELECT notes=$2 FROM transactions WHERE id=$1", draft, notes)
		yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)
		body := fmt.Sprintf(`{"transactionDate":%q,"description":"Updated description","amount":12000000,"referenceNumber":"REF-UPDATED","notes":"Updated notes"}`, yesterday)
		if e := change(tx, draft, "edit", body, "testuser"); e != nil {
			t.Fatal(e)
		}
		assertTransaction(t, tx, `SELECT amount=12000000 AND transaction_date::text=$2 AND description='Updated description' AND reference_number='REF-UPDATED' AND notes='Updated notes' AND transaction_number='TRX-TEST-0001' FROM transactions WHERE id=$1`, draft, yesterday)
		if e := change(tx, posted, "edit", body, "testuser"); e == nil || !strings.Contains(e.Error(), "Only draft transactions") {
			t.Fatal(e)
		}
	})
	run("posting", func(t *testing.T, tx pgx.Tx) {
		for i, amount := range []string{"1000000", "2000000", "8000000", "10000000", "15000000", "6000000", "5000000"} {
			in := sessionDraft{posting: input(amount)}
			if amount == "6000000" {
				in.ProjectID = project
			}
			if amount == "15000000" {
				in.Variables = map[string]json.Number{"amount": in.Amount}
			}
			id, e := saveSessionDraft(ctx, tx, in, "testuser")
			if e != nil {
				t.Fatal(e)
			}
			assertTransaction(t, tx, "SELECT transaction_number IS NULL FROM transactions WHERE id=$1", id)
			if e = postJournal(ctx, tx, id, "testuser"); e != nil {
				t.Fatal(e)
			}
			assertTransaction(t, tx, `SELECT status='POSTED' AND posted_at IS NOT NULL AND posted_by='testuser' AND transaction_number=$2 FROM transactions WHERE id=$1`, id, fmt.Sprintf("TRX-%d-%04d", now.Year(), i+1))
			assertTransaction(t, tx, `SELECT count(*)=2 AND sum(debit_amount)=$2::text::numeric AND sum(credit_amount)=$2::text::numeric AND bool_and(coalesce(id_project::text,'')=$3 AND ((id_account=$4 AND debit_amount>0 AND credit_amount=0) OR (id_account=$5 AND credit_amount>0 AND debit_amount=0))) FROM journal_entries WHERE id_transaction=$1`, id, amount, in.ProjectID, bank, income)
		}
		if e := postJournal(ctx, tx, posted, "testuser"); !errors.Is(e, conflict) {
			t.Fatal(e)
		}
	})
	run("void", func(t *testing.T, tx pgx.Tx) {
		for _, tc := range []struct{ amount, reason, notes, user string }{
			{"4000000", "INPUT_ERROR", "Testing void functionality", "testuser"}, {"9000000", "DUPLICATE", "Duplicate", "testuser"}, {"3000000", "OTHER", "Custom reason for void", "voiduser"},
		} {
			id, e := saveSessionDraft(ctx, tx, sessionDraft{posting: input(tc.amount), ProjectID: project}, "testuser")
			if e != nil {
				t.Fatal(e)
			}
			if e = postJournal(ctx, tx, id, "testuser"); e != nil {
				t.Fatal(e)
			}
			body := fmt.Sprintf(`{"reason":%q,"notes":%q}`, tc.reason, tc.notes)
			if e = change(tx, id, "void", body, tc.user); e != nil {
				t.Fatal(e)
			}
			assertTransaction(t, tx, `SELECT status='VOID' AND void_reason=$2 AND void_notes=$3 AND voided_by=$4 AND voided_at IS NOT NULL FROM transactions WHERE id=$1`, id, tc.reason, tc.notes, tc.user)
			assertTransaction(t, tx, `SELECT count(*)=4 AND count(DISTINCT journal_number)=4 AND count(DISTINCT id_reversed_entry)=2 AND bool_and(id_project=$2) FROM journal_entries WHERE id_transaction=$1`, id, project)
			assertTransaction(t, tx, `SELECT count(*)=2 AND bool_and(r.id_account=o.id_account AND r.debit_amount=o.credit_amount AND r.credit_amount=o.debit_amount AND NOT o.is_reversal AND o.voided_at IS NOT NULL) FROM journal_entries r JOIN journal_entries o ON o.id=r.id_reversed_entry WHERE r.is_reversal AND r.id_transaction=$1`, id)
			assertTransaction(t, tx, `SELECT NOT EXISTS(SELECT FROM journal_entries WHERE id_transaction=$1 GROUP BY id_account HAVING sum(debit_amount-credit_amount)<>0)`, id)
		}
		for _, id := range []string{draft, voided} {
			if e := change(tx, id, "void", `{"reason":"OTHER"}`, "testuser"); e == nil || !strings.Contains(e.Error(), "Only posted transactions") {
				t.Fatal(e)
			}
		}
	})
	run("rollbackReversal", func(t *testing.T, tx pgx.Tx) {
		// The transaction constraint fails after the reversal lines are written.
		err := pgx.BeginFunc(ctx, tx, func(nested pgx.Tx) error {
			return change(nested, posted, "void", `{"reason":"INVALID_REASON"}`, "testuser")
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.ConstraintName != "chk_void_reason" {
			t.Fatal(err)
		}
		assertTransaction(t, tx, `SELECT status='POSTED' AND voided_at IS NULL FROM transactions WHERE id=$1`, posted)
		assertTransaction(t, tx, `SELECT count(*)=2 AND bool_and(NOT is_reversal AND voided_at IS NULL) FROM journal_entries WHERE id_transaction=$1`, posted)
	})
	run("delete", func(t *testing.T, tx pgx.Tx) {
		id, e := createTemplateDraft(ctx, tx, input("1000000"), "testuser")
		if e != nil {
			t.Fatal(e)
		}
		if e = change(tx, id, "delete", "", "testuser"); e != nil {
			t.Fatal(e)
		}
		assertTransaction(t, tx, "SELECT NOT EXISTS(SELECT FROM transactions WHERE id=$1)", id)
		for _, id := range []string{posted, voided} {
			if e = change(tx, id, "delete", "", "testuser"); e == nil || !strings.Contains(e.Error(), "Only draft transactions") {
				t.Fatal(e)
			}
		}
	})
	run("fromDraft", func(t *testing.T, tx pgx.Tx) {
		for _, amount := range []string{"2500000", "3500000", "4500000"} {
			var receipt string
			e := tx.QueryRow(ctx, `INSERT INTO draft_transactions(source,transaction_date,amount,merchant_name,source_reference) VALUES('TELEGRAM',current_date,$1::text::numeric,'Amazing Store','REF-DRAFT-001') RETURNING id::text`, amount).Scan(&receipt)
			if e != nil {
				t.Fatal(e)
			}
			in := input(amount)
			in.Description = "Transaction from draft"
			want := in.Description
			if amount == "3500000" {
				in.Amount = ""
			}
			if amount == "4500000" {
				in.Description = ""
				want = "Amazing Store"
			}
			id, e := approveReceiptDraft(ctx, tx, receipt, "testuser", in)
			if e != nil {
				t.Fatal(e)
			}
			assertTransaction(t, tx, `SELECT transaction_number IS NULL AND status='DRAFT' AND amount=$2::text::numeric AND description=$3 AND reference_number='REF-DRAFT-001' AND created_by='testuser' FROM transactions WHERE id=$1`, id, amount, want)
		}
	})
	run("reconciliation", func(t *testing.T, tx pgx.Tx) {
		id, e := reconciliationDraft(ctx, tx, tpl, today, "1500000", "Reconciliation transaction", "reconciler")
		if e != nil {
			t.Fatal(e)
		}
		assertTransaction(t, tx, `SELECT status='DRAFT' AND transaction_number IS NULL AND description='Reconciliation transaction' AND created_by='reconciler' AND amount=1500000 FROM transactions WHERE id=$1`, id)
	})
}

func assertTransaction(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	var ok bool
	if e := tx.QueryRow(t.Context(), sql, args...).Scan(&ok); e != nil || !ok {
		t.Fatalf("%s %v: %v", sql, args, e)
	}
}
