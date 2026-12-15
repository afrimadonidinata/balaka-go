package web

import (
	"encoding/csv"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

// Replay the first two journal postings of each f06fd53 demo before later
// asset, project and payroll events. Only the accounting columns are used.
func openingDemo(t *testing.T, db *pgxpool.Pool, cfg Config, pack string) {
	ctx := t.Context()
	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, pack) != 303 {
		t.Fatal("setup", pack)
	}
	file, e := os.Open("testdata/opening/" + pack + ".csv")
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	rows, e := csv.NewReader(file).ReadAll()
	if e != nil || len(rows) != 3 {
		t.Fatal("demo rows", e)
	}
	for _, r := range rows[1:] {
		if len(r) != 8 || r[7] != "POST" || r[3] != "" {
			t.Fatal(r)
		}
		e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			in := posting{TransactionDate: r[0], Description: r[4], Amount: json.Number(r[2])}
			in.AccountSlots = map[string]string{}
			for slot, code := range map[string]string{"BANK": "1.1.02", "PENDAPATAN": "4.1.01"} {
				if slot == "PENDAPATAN" && pack != "it-service" {
					continue
				}
				var account string
				if err := tx.QueryRow(ctx, "SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code).Scan(&account); err != nil {
					return err
				}
				in.AccountSlots[slot] = account
			}
			if err := tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name=$1 AND active AND is_current_version", r[1]).Scan(&in.TemplateID); err != nil {
				return err
			}
			id, err := createJournal(ctx, tx, in, "wizard", "", false)
			if err != nil {
				return err
			}
			return postJournal(ctx, tx, id, "wizard")
		})
		if e != nil {
			t.Fatal(r[1], e)
		}
	}
	var debit, credit string
	e = db.QueryRow(ctx, "SELECT sum(debit_amount)::bigint::text,sum(credit_amount)::bigint::text FROM journal_entries WHERE posted_at IS NOT NULL").Scan(&debit, &credit)
	want := map[string]string{"campus": "1100000000", "coffee-shop": "256500000", "online-seller": "345000000", "it-service": "666500000"}[pack]
	if e != nil || debit != want || credit != want {
		t.Fatal(debit, credit, want, e)
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		srv := httptest.NewServer(h)
		defer srv.Close()
		if out, err := exec.CommandContext(ctx, "node", "../../browser/opening.mjs", srv.URL, pack).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
}
