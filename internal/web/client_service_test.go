package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type clientFixture struct {
	*testing.T
	ctx context.Context
	tx  pgx.Tx
	seq int
}

func (f *clientFixture) check(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f *clientFixture) create() obj {
	f.Helper()
	f.seq++
	row, err := saveClient(f.ctx, f.tx, clientKey{}, obj{"code": fmt.Sprintf("CLI-%03d", f.seq), "name": fmt.Sprintf("Test Client %03d", f.seq)})
	f.check(err)
	return row
}
func clientID(c obj) clientKey { return clientKey{id: c["id"].(string)} }
func (f *clientFixture) get(key clientKey) obj {
	f.Helper()
	row, err := findClient(f.ctx, f.tx, key)
	f.check(err)
	return row
}
func (f *clientFixture) missing(err error, message string) {
	f.Helper()
	if !errors.Is(err, pgx.ErrNoRows) || !strings.Contains(err.Error(), message) {
		f.Fatalf("expected missing client (%s), got %v", message, err)
	}
}

func checkClientService(t *testing.T, db *pgxpool.Pool) {
	run := func(name string, fn func(*clientFixture)) {
		t.Run(name, func(t *testing.T) {
			tx, err := db.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(t.Context())
			fn(&clientFixture{T: t, ctx: t.Context(), tx: tx})
		})
	}
	missing := clientKey{id: "00000000-0000-0000-0000-000000000047"}
	run("findByIdShouldReturnClient", func(f *clientFixture) {
		c := f.create()
		got := f.get(clientID(c))
		for _, k := range []string{"id", "code", "name"} {
			if c[k] != got[k] {
				f.Fatal(got)
			}
		}
	})
	run("findByIdShouldThrowForInvalidId", func(f *clientFixture) {
		_, err := findClient(f.ctx, f.tx, missing)
		f.missing(err, "Client not found with id")
	})
	run("findByCodeShouldReturnClient", func(f *clientFixture) {
		c := f.create()
		got := f.get(clientKey{code: c["code"].(string)})
		if got["code"] != c["code"] || got["id"] != c["id"] {
			f.Fatal(got)
		}
	})
	run("findByCodeShouldThrowForInvalidCode", func(f *clientFixture) {
		_, err := findClient(f.ctx, f.tx, clientKey{code: "INVALID-CODE"})
		f.missing(err, "Client not found with code")
	})
	run("findAllShouldReturnPaginatedResults", func(f *clientFixture) {
		_, initial, err := clientPage(f.ctx, f.tx, "", "", 0, 10)
		f.check(err)
		for range 12 {
			f.create()
		}
		seen := map[any]bool{}
		for offset := 0; offset <= initial+12; offset += 10 {
			rows, total, err := clientPage(f.ctx, f.tx, "", "", offset, 10)
			f.check(err)
			if total != initial+12 || len(rows) != min(10, total-offset) {
				f.Fatal(total, len(rows))
			}
			for _, row := range rows {
				if seen[row["id"]] {
					f.Fatal("duplicate", row)
				}
				seen[row["id"]] = true
			}
		}
		if len(seen) != initial+12 {
			f.Fatal(len(seen))
		}
	})
	run("findByFiltersShouldFilterByActiveStatus", func(f *clientFixture) {
		f.create()
		inactive := f.create()
		f.check(setClientActive(f.ctx, f.tx, clientID(inactive), false))
		rows, _, err := clientPage(f.ctx, f.tx, "true", "", 0, 10)
		f.check(err)
		if len(rows) == 0 {
			f.Fatal("missing active clients")
		}
		for _, c := range rows {
			if c["active"] != true || c["id"] == inactive["id"] {
				f.Fatal(c)
			}
		}
	})
	run("findByFiltersShouldSearchByName", func(f *clientFixture) {
		f.create()
		c, err := saveClient(f.ctx, f.tx, clientKey{}, obj{"code": "CLI-XYZ", "name": "Unique Client Name XYZ"})
		f.check(err)
		rows, total, err := clientPage(f.ctx, f.tx, "", "Unique", 0, 10)
		f.check(err)
		if total != 1 || len(rows) != 1 || rows[0]["id"] != c["id"] || rows[0]["name"] != c["name"] {
			f.Fatal(rows)
		}
	})
	run("findActiveClientsShouldReturnOnlyActive", func(f *clientFixture) {
		active, inactive := f.create(), f.create()
		f.check(setClientActive(f.ctx, f.tx, clientID(inactive), false))
		rows, err := activeClients(f.ctx, f.tx)
		f.check(err)
		found := false
		for _, c := range rows {
			if c["active"] != true || c["id"] == inactive["id"] {
				f.Fatal(c)
			}
			found = found || c["id"] == active["id"]
		}
		if !found {
			f.Fatal("active client missing")
		}
	})
	run("createShouldSaveWithActiveStatus", func(f *clientFixture) {
		c := f.create()
		if c["id"] == nil || c["active"] != true {
			f.Fatal(c)
		}
	})
	run("createShouldPersistAllFields", func(f *clientFixture) {
		fields := obj{"code": "CLI-FULL", "name": "Test Client", "contactPerson": "John Doe", "email": "john@example.com", "phone": "081234567890", "address": "Jl. Test No. 123", "notes": "Test notes", "npwp": "12.345.678.9-012.345", "nitku": "1234567890123456789012", "nik": "1234567890123456", "idType": "TIN"}
		saved, err := saveClient(f.ctx, f.tx, clientKey{}, fields)
		f.check(err)
		got := f.get(clientID(saved))
		for k, v := range fields {
			if got[k] != v {
				f.Fatal(k, got[k])
			}
		}
	})
	for _, name := range []string{"createShouldThrowForDuplicateCode", "updateShouldThrowForDuplicateCode"} {
		run(name, func(f *clientFixture) {
			first := f.create()
			var key clientKey
			var second obj
			if strings.HasPrefix(name, "update") {
				second = f.create()
				key = clientID(second)
			}
			// Roll back the failed statement to a savepoint before checking both rows.
			err := pgx.BeginFunc(f.ctx, f.tx, func(tx pgx.Tx) error {
				_, err := saveClient(f.ctx, tx, key, obj{"code": first["code"], "name": "Duplicate"})
				return err
			})
			if !errors.Is(err, duplicateClient) || !strings.Contains(err.Error(), "Client code already exists") {
				f.Fatal(err)
			}
			if f.get(clientID(first))["name"] != first["name"] {
				f.Fatal("first client modified")
			}
			if second != nil && f.get(key)["code"] != second["code"] {
				f.Fatal("second client renamed")
			}
		})
	}
	run("updateShouldModifyFields", func(f *clientFixture) {
		c := f.create()
		key := clientID(c)
		c["name"], c["contactPerson"], c["email"] = "Updated Name", "Jane Doe", "jane@example.com"
		updated, err := saveClient(f.ctx, f.tx, key, c)
		f.check(err)
		got := f.get(key)
		for _, k := range []string{"name", "contactPerson", "email"} {
			if updated[k] != c[k] || got[k] != c[k] {
				f.Fatal(k, got)
			}
		}
	})
	run("updateShouldAllowChangingCode", func(f *clientFixture) {
		c := f.create()
		c["code"] = "NEW-47"
		updated, err := saveClient(f.ctx, f.tx, clientID(c), c)
		f.check(err)
		if updated["code"] != "NEW-47" || f.get(clientKey{code: "NEW-47"})["id"] != c["id"] {
			f.Fatal(updated)
		}
	})
	run("updateShouldThrowForNonExistentClient", func(f *clientFixture) {
		_, err := saveClient(f.ctx, f.tx, missing, obj{"code": "CLI-MISSING", "name": "Test Client"})
		f.missing(err, "Client not found")
	})
	for _, tc := range []struct {
		name   string
		active bool
	}{
		{"deactivateShouldSetActiveFalse", false}, {"activateShouldSetActiveTrue", true},
	} {
		run(tc.name, func(f *clientFixture) {
			c := f.create()
			if c["active"] != true {
				f.Fatal(c)
			}
			key := clientID(c)
			f.check(setClientActive(f.ctx, f.tx, key, false))
			if tc.active {
				f.check(setClientActive(f.ctx, f.tx, key, true))
			}
			if f.get(key)["active"] != tc.active {
				f.Fatal("unexpected active status")
			}
		})
	}
	run("deactivateShouldThrowForNonExistent", func(f *clientFixture) { f.missing(setClientActive(f.ctx, f.tx, missing, false), "Client not found") })
	run("activateShouldThrowForNonExistent", func(f *clientFixture) { f.missing(setClientActive(f.ctx, f.tx, missing, true), "Client not found") })
	run("countActiveClientsShouldReturnCorrectCount", func(f *clientFixture) {
		before, err := countActiveClients(f.ctx, f.tx)
		f.check(err)
		f.create()
		f.create()
		f.check(setClientActive(f.ctx, f.tx, clientID(f.create()), false))
		after, err := countActiveClients(f.ctx, f.tx)
		f.check(err)
		if after != before+2 {
			f.Fatal(before, after)
		}
	})
}
