package web

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const missingJournalID = "00000000-0000-0000-0000-000000000000"

func servicePosting(f *authFixture) posting {
	account := func(code string) string {
		return f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code)
	}
	return posting{TransactionDate: "2056-01-15", Description: "Service revenue", Lines: []line{
		{AccountID: account("1.1.02"), Debit: "15000000"}, {AccountID: account("4.1.01"), Credit: "15000000"},
	}}
}

func postServiceEntry(t *testing.T, db *pgxpool.Pool, in posting) string {
	t.Helper()
	ctx := t.Context()
	var id string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var err error
		id, err = createJournal(ctx, tx, in, "wizard", "", true)
		if err != nil {
			return err
		}
		var count int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM transactions t JOIN journal_entries j ON j.id_transaction=t.id
 WHERE t.id=$1 AND t.status='DRAFT' AND t.transaction_number IS NULL AND j.posted_at IS NULL`, id).Scan(&count); err != nil {
			return err
		}
		if id == "" || count != 2 {
			t.Fatalf("draft %q has %d lines", id, count)
		}
		return postJournal(ctx, tx, id, "wizard")
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func checkJournalIntegration(t *testing.T, db *pgxpool.Pool, cfg Config) {
	f := journalFixture(t, db, cfg)
	ctx := t.Context()
	in := servicePosting(f)
	if total, err := totals(in.Lines); err != nil || total != "15000000.00" {
		t.Fatal(total, err)
	}
	bad := append([]line(nil), in.Lines...)
	bad[1].Credit = "14999999.99"
	if _, err := totals(bad); !errors.Is(err, invalid) {
		t.Fatal("imbalance", err)
	}
	for _, lines := range [][]line{nil, in.Lines[:1], bad} {
		draft := in
		draft.Lines = lines
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			_, err := createJournal(ctx, tx, draft, "wizard", "", true)
			return err
		})
		if !errors.Is(err, invalid) {
			t.Fatal("invalid draft", err)
		}
	}
	id := postServiceEntry(t, db, in)
	if f.scalar(`SELECT count(*)::text FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction WHERE t.id=$1 AND t.status='POSTED' AND t.transaction_number LIKE 'TRX-2056-%' AND j.journal_number IS NOT NULL AND j.posted_at IS NOT NULL`, id) != "2" {
		t.Fatal("posting")
	}
	rows, err := journalLines(ctx, db, id, "", "")
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for i, row := range rows {
		want := f.scalar("SELECT id::text FROM journal_entries WHERE id_transaction=$1 AND line_order=$2", id, i+1)
		if row["id"] != want || row["transactionId"] != id {
			t.Fatal(row)
		}
	}
	void := func(reason string) error {
		r := httptest.NewRequest("POST", "/api/transactions/"+id+"/void", strings.NewReader(`{"reason":"`+reason+`","notes":"Test void reason"}`))
		return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return changeJournal(ctx, tx, id, "wizard", "void", r) })
	}
	for _, reason := range []string{"", "   "} {
		if err := void(reason); !errors.Is(err, invalid) {
			t.Fatal("blank void", err)
		}
	}
	if err := void("OTHER"); err != nil {
		t.Fatal(err)
	}
	if f.scalar(`SELECT count(*)::text FROM journal_entries WHERE id_transaction=$1 AND NOT is_reversal AND voided_at IS NOT NULL AND void_reason='OTHER' AND EXISTS (SELECT FROM transactions WHERE id=$1 AND status='VOID' AND void_notes='Test void reason')`, id) != "2" {
		t.Fatal("void metadata")
	}
}

func checkJournalService(t *testing.T, db *pgxpool.Pool, cfg Config) {
	f := journalFixture(t, db, cfg)
	ctx := t.Context()
	s := &Server{db: db}
	for _, key := range [][2]string{{missingJournalID, ""}, {"", "missing"}} {
		if rows, err := journalLines(ctx, db, "", key[0], key[1]); !errors.Is(err, pgx.ErrNoRows) || len(rows) != 0 {
			t.Fatal(rows, err)
		}
	}
	if rows, err := journalLines(ctx, db, missingJournalID, "", ""); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if rows, err := journalImpacts(ctx, db, missingJournalID); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	in := servicePosting(f)
	previous := in
	previous.TransactionDate = "2055-12-31"
	previous.Lines = []line{{AccountID: in.Lines[0].AccountID, Debit: "10"}, {AccountID: in.Lines[1].AccountID, Credit: "10"}}
	postServiceEntry(t, db, previous)
	previous.TransactionDate = in.TransactionDate
	previous.Description = "Earlier payment"
	postServiceEntry(t, db, previous)
	id := postServiceEntry(t, db, in)
	impacts, err := journalImpacts(ctx, db, id)
	if err != nil || len(impacts) != 2 {
		t.Fatal(impacts, err)
	}
	for i, want := range [][3]string{{"1.1.02", "15000000", "0"}, {"4.1.01", "0", "15000000"}} {
		row := impacts[i]
		if row["accountCode"] != want[0] {
			t.Fatal(row)
		}
		for k, v := range map[string]string{"debitMovement": want[1], "creditMovement": want[2], "beforeBalance": "20", "afterBalance": "15000020"} {
			if !dec(row[k].(string)).Equal(dec(v)) {
				t.Fatal(k, row)
			}
		}
	}
	checkServicePages(t, s, in.Lines[0].AccountID, id)
}

func checkServicePages(t *testing.T, s *Server, account, id string) {
	const day = "2056-01-15"
	for _, tc := range []struct {
		date                     string
		page, size, count, total int
	}{
		{day, 0, 2, 2, 4}, {day, 1, 2, 2, 4}, {day, 0, 10, 4, 4}, {"2056-01-16", 0, 10, 0, 0},
	} {
		w := httptest.NewRecorder()
		s.journalRange(w, httptest.NewRequest("GET", "/", nil), tc.date, tc.date, tc.page, tc.size)
		var result struct {
			Content                     []obj
			Number, Size, TotalElements int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || result.Number != tc.page || result.Size != tc.size || result.TotalElements != tc.total || len(result.Content) != tc.count {
			t.Fatal(w.Body.String(), err)
		}
		if tc.size == 2 {
			for _, row := range result.Content {
				if (row["transactionId"] == id) != (tc.page == 1) {
					t.Fatal(tc, row)
				}
			}
		}
	}
	ctx := t.Context()
	for _, details := range []bool{false, true} {
		if _, err := s.ledgerData(ctx, missingJournalID, day, day, details); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("missing account", err)
		}
	}
	for _, search := range []string{"", "REVENUE"} {
		data, err := s.ledgerData(ctx, account, day, day, true)
		if err != nil {
			t.Fatal(err)
		}
		rows := data["entries"].([]obj)
		if data["accountCode"] != "1.1.02" || len(rows) != 2 || rows[0]["runningBalance"] != json.Number("20.00") || rows[1]["runningBalance"] != json.Number("15000020.00") || rows[1]["transactionId"] != id {
			t.Fatal(data)
		}
		for key, want := range map[string]json.Number{"openingBalance": "10.00", "closingBalance": "15000020.00", "totalDebit": "15000010.00", "totalCredit": "0.00"} {
			if data[key] != want {
				t.Fatal(key, data)
			}
		}
		d := obj{}
		ledgerPage(httptest.NewRequest("GET", "/?search="+search, nil), d, data, 0, 1)
		page := d["Rows"].([]obj)
		count := 2
		if search != "" {
			count = 1
		}
		if d["Count"] != count || d["Current"] != 1 || len(page) != 1 || page[0]["transactionId"] != rows[2-count]["transactionId"] {
			t.Fatal(d)
		}
	}
}
