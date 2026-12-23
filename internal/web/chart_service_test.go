package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkChartService(t *testing.T, db *pgxpool.Pool, cfg Config) {
	f := journalFixture(t, db, cfg)
	s := &Server{db: db}
	ctx := t.Context()
	find := func(filter chartFilter) obj {
		t.Helper()
		rows, err := chartAccounts(ctx, db, filter)
		if err != nil || len(rows) != 1 {
			t.Fatalf("lookup %+v: %d rows, %v", filter, len(rows), err)
		}
		return rows[0]
	}
	for _, filter := range []chartFilter{{id: "00000000-0000-0000-0000-000000000000"}, {code: "99.99.99"}} {
		if _, err := chartAccounts(ctx, db, filter); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("missing %+v: %v", filter, err)
		}
	}
	cash := find(chartFilter{code: "1.1.01"})
	id := cash["id"].(string)
	if find(chartFilter{id: id})["accountCode"] != "1.1.01" {
		t.Fatal("cash lookup")
	}
	leaf, err := chartRelations(ctx, db, id)
	if err != nil || leaf.children || leaf.entries || leaf.parent == "" || leaf.parent != cash["parentId"] {
		t.Fatal(leaf, err)
	}
	parent, err := chartRelations(ctx, db, leaf.parent)
	if err != nil || !parent.children || parent.parent == "" {
		t.Fatal(parent, err)
	}
	root, err := chartRelations(ctx, db, parent.parent)
	if err != nil || root.parent != "" || !root.children {
		t.Fatal(root, err)
	}
	change := func(method, path string, input accountInput, status int) obj {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/accounts"+path, bytes.NewReader(body))
		w := httptest.NewRecorder()
		s.chart(w, r, "admin", []string{"ADMIN"}, true)
		var result obj
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return result
	}
	expense := accountInput{AccountCode: "9.9.99", AccountName: "Test Account", AccountType: "EXPENSE", NormalBalance: "DEBIT"}
	created := change("POST", "", expense, 201)
	if created["id"] == nil || created["id"] != find(chartFilter{code: "9.9.99"})["id"] || created["accountCode"] != "9.9.99" {
		t.Fatal(created)
	}
	update := accountInput{AccountCode: "1.1.01", AccountName: "Duplicate", AccountType: "ASSET", NormalBalance: "DEBIT"}
	if change("POST", "", update, 400)["message"] != "Account code already exists: 1.1.01" || find(chartFilter{code: "1.1.01"})["accountName"] != cash["accountName"] {
		t.Fatal("duplicate code")
	}
	update.AccountName = "Updated Name"
	update.ParentID = leaf.parent
	change("PUT", "/"+id, update, 200)
	updated := find(chartFilter{id: id})
	if updated["accountName"] != "Updated Name" || updated["parentId"] != leaf.parent || updated["isCashBank"] != true {
		t.Fatal(updated)
	}
	change("PUT", "/"+id+"/deactivate", accountInput{}, 200)
	if find(chartFilter{id: id})["active"] != false {
		t.Fatal("still active")
	}
	checkChartLists(t, db, id, parent.parent)
	change("PUT", "/"+id+"/activate", accountInput{}, 200)
	if find(chartFilter{id: id})["active"] != true {
		t.Fatal("still inactive")
	}
	in := servicePosting(f)
	in.Lines[0].AccountID = id
	postServiceEntry(t, db, in)
	used, err := chartRelations(ctx, db, id)
	if err != nil || !used.entries {
		t.Fatal(used, err)
	}
	change("PUT", "/"+id+"/deactivate", accountInput{}, 409)
	if find(chartFilter{id: id})["active"] != true {
		t.Fatal("posted account disabled")
	}
}

func checkChartLists(t *testing.T, db *pgxpool.Pool, inactive, root string) {
	for _, filter := range []chartFilter{{}, {activeOnly: true}, {rootsOnly: true}} {
		rows, err := chartAccounts(t.Context(), db, filter)
		if err != nil || len(rows) == 0 {
			t.Fatal(filter, err)
		}
		previous := ""
		var foundRoot, foundInactive bool
		for _, row := range rows {
			code := row["accountCode"].(string)
			if code <= previous || filter.rootsOnly && row["parentId"] != nil || filter.activeOnly && row["active"] != true {
				t.Fatal(filter, row)
			}
			previous = code
			foundRoot = foundRoot || row["id"] == root
			foundInactive = foundInactive || row["id"] == inactive
		}
		if !foundRoot || foundInactive != (!filter.activeOnly && !filter.rootsOnly) {
			t.Fatal("unexpected membership", filter)
		}
	}
}
