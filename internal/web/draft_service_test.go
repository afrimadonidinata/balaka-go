package web

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// testdata/draft_service.sql is the Java V910 integration fixture. Use a
// rollback per case so transitions cannot affect the filters or counts.
func checkDraftService(t *testing.T, db *pgxpool.Pool) {
	seed, err := os.ReadFile("testdata/draft_service.sql")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "d0000000-0000-0000-0000-00000000000"
	const missing = prefix + "9"
	const admin = "admin"
	creator := admin
	run := func(name string, fn func(*testing.T, context.Context, pgx.Tx)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			if _, err = tx.Exec(ctx, "DELETE FROM draft_transactions;"+string(seed)); err != nil {
				t.Fatal(err)
			}
			fn(t, ctx, tx)
		})
	}
	read := func(t *testing.T, ctx context.Context, tx pgx.Tx, id string) obj {
		t.Helper()
		data, err := findReceiptDraft(ctx, tx, id)
		if err != nil {
			t.Fatal(err)
		}
		var row obj
		if err = json.Unmarshal(data, &row); err != nil {
			t.Fatal(err)
		}
		if row["draftId"] != id {
			t.Fatal(row)
		}
		return row
	}
	for _, tc := range []struct {
		name, status string
		owner        *string
		want         string
	}{
		{"findPending", "PENDING", nil, "1623"},
		{"filterAll", "", nil, "162345"},
		{"filterPending", "PENDING", nil, "1623"},
		{"filterApproved", "APPROVED", nil, "4"},
		{"filterRejected", "REJECTED", nil, "5"},
		{"byUser", "", &creator, "162345"},
		{"pendingByUser", "PENDING", &creator, "1623"},
	} {
		run(tc.name, func(t *testing.T, ctx context.Context, tx pgx.Tx) {
			if tc.owner != nil {
				if _, err := tx.Exec(ctx, "INSERT INTO draft_transactions(source,created_by) VALUES('MANUAL','another-user')"); err != nil {
					t.Fatal(err)
				}
			}
			filter := draftFilter{Status: tc.status, Creator: tc.owner}
			ids := func(page, size int) []string {
				t.Helper()
				rows, e := filter.page(ctx, tx, page, size)
				if e != nil {
					t.Fatal(e)
				}
				got := []string{}
				for _, row := range rows {
					if tc.status != "" && row["status"] != tc.status {
						t.Fatal(row)
					}
					got = append(got, row["id"].(string))
				}
				return got
			}
			var want []string
			for _, n := range tc.want {
				want = append(want, prefix+string(n))
			}
			if got := ids(0, 10); !slices.Equal(got, want) {
				t.Fatalf("got %v want %v", got, want)
			}
			if got := ids(1, 2); !slices.Equal(got, want[min(2, len(want)):min(4, len(want))]) {
				t.Fatal(got)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		owner *string
		want  int64
	}{{"countPending", nil, 5}, {"countPendingByUser", &creator, 4}} {
		run(tc.name, func(t *testing.T, ctx context.Context, tx pgx.Tx) {
			if _, err := tx.Exec(ctx, "INSERT INTO draft_transactions(source,created_by) VALUES('MANUAL','another-user')"); err != nil {
				t.Fatal(err)
			}
			got, err := (draftFilter{Status: "PENDING", Creator: tc.owner}).count(ctx, tx)
			if err != nil || got != tc.want {
				t.Fatal(got, err)
			}
		})
	}
	for _, op := range []string{"find", "delete", "approve", "reject"} {
		run("missing/"+op, func(t *testing.T, ctx context.Context, tx pgx.Tx) {
			var e error
			switch op {
			case "find":
				_, e = findReceiptDraft(ctx, tx, missing)
			case "delete":
				e = deleteReceiptDraft(ctx, tx, missing)
			case "approve":
				_, e = approveReceiptDraft(ctx, tx, missing, admin, posting{TemplateID: prefix + "8", Description: "test"})
			case "reject":
				e = rejectReceiptDraft(ctx, tx, missing, admin, "test reason")
			}
			if !errors.Is(e, pgx.ErrNoRows) || !strings.Contains(e.Error(), "Draft not found") {
				t.Fatal(e)
			}
		})
	}
	run("rejectPending", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		if err := rejectReceiptDraft(ctx, tx, prefix+"2", admin, "Invalid receipt"); err != nil {
			t.Fatal(err)
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT status='REJECTED' AND rejection_reason='Invalid receipt' AND processed_by='admin' AND processed_at IS NOT NULL FROM draft_transactions WHERE id=$1`, prefix+"2").Scan(&ok); err != nil || !ok {
			t.Fatal(ok, err)
		}
	})
	run("rejectApproved", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		if e := rejectReceiptDraft(ctx, tx, prefix+"4", admin, "test"); !errors.Is(e, errDraftProcessed) || read(t, ctx, tx, prefix+"4")["status"] != "APPROVED" {
			t.Fatal(e)
		}
	})
	run("approveRejected", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		_, e := approveReceiptDraft(ctx, tx, prefix+"5", admin, posting{TemplateID: prefix + "8", Description: "test"})
		if !errors.Is(e, errDraftProcessed) || read(t, ctx, tx, prefix+"5")["status"] != "REJECTED" {
			t.Fatal(e)
		}
	})
	run("findPendingById", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		row := read(t, ctx, tx, prefix+"1")
		if row["merchant"] != "Toko Bangunan Jaya" || row["status"] != "PENDING" {
			t.Fatal(row)
		}
	})
	run("findApprovedById", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		if row := read(t, ctx, tx, prefix+"4"); row["status"] != "APPROVED" {
			t.Fatal(row)
		}
	})
	run("deletePending", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		if e := deleteReceiptDraft(ctx, tx, prefix+"3"); e != nil {
			t.Fatal(e)
		}
		if _, e := findReceiptDraft(ctx, tx, prefix+"3"); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal(e)
		}
	})
	for _, tc := range []struct{ key, status string }{{"4", "APPROVED"}, {"5", "REJECTED"}} {
		run("delete/"+tc.status, func(t *testing.T, ctx context.Context, tx pgx.Tx) {
			id := prefix + tc.key
			if e := deleteReceiptDraft(ctx, tx, id); !errors.Is(e, errDeleteProcessed) || read(t, ctx, tx, id)["status"] != tc.status {
				t.Fatal(e)
			}
		})
	}
	run("saveManual", func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		today := time.Now().Format(time.DateOnly)
		data, e := saveReceiptDraft(ctx, tx, "MANUAL", "testuser", receiptDraft{Merchant: "Test Merchant Save", Amount: "100000", TransactionDate: today})
		if e != nil {
			t.Fatal(e)
		}
		var saved obj
		if e = json.Unmarshal(data, &saved); e != nil {
			t.Fatal(e)
		}
		id := saved["draftId"].(string)
		row := read(t, ctx, tx, id)
		if !uuid.MatchString(id) || row["merchant"] != "Test Merchant Save" || row["amount"] != float64(100000) || row["transactionDate"] != today || row["status"] != "PENDING" {
			t.Fatal(row)
		}
		var ok bool
		if e = tx.QueryRow(ctx, "SELECT source='MANUAL' AND created_by='testuser' FROM draft_transactions WHERE id=$1", id).Scan(&ok); e != nil || !ok {
			t.Fatal(ok, e)
		}
	})
}

func checkDraftServiceHTTP(f *authFixture) {
	f.login("ADMIN")
	web := *f
	f.device()
	insert := func(owner string) string {
		return f.scalar(`INSERT INTO draft_transactions(source,merchant_name,created_by) VALUES('MANUAL','Pagination',$1) RETURNING id::text`, owner)
	}
	const path = "/api/analysis/drafts?size=1&page="
	page := func(n string) obj { return f.json("GET", path+n, "", 200)["data"].(obj) }
	before := page("0")["totalElements"].(float64)
	first := insert("auth-ADMIN")
	second := insert("auth-ADMIN")
	insert("auth-STAFF")
	for n, id := range map[string]string{"0": second, "1": first} {
		data := page(n)
		items := data["items"].([]any)
		if data["totalElements"] != before+2 || len(items) != 1 || items[0].(obj)["id"] != id {
			f.t.Fatal(data)
		}
	}
	f.send("GET", path+"-1", "", 400)
	web.send("POST", "/drafts/"+first+"/reject", "reason=Invalid+receipt", 200)
	web.send("DELETE", "/drafts/"+first, "", 409)
	if f.scalar("SELECT status FROM draft_transactions WHERE id=$1", first) != "REJECTED" {
		f.t.Fatal("lost rejected receipt")
	}
	web.send("DELETE", "/drafts/"+second, "", 204)
	if page("0")["totalElements"] != before {
		f.t.Fatal("pending count did not return to baseline")
	}
}
