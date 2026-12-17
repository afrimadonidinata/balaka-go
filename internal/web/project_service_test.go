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

type projectFixture struct {
	*testing.T
	ctx           context.Context
	tx            pgx.Tx
	client, other string
}

func (f projectFixture) check(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f projectFixture) save(id string, p obj) obj {
	f.Helper()
	saved, err := saveProject(f.ctx, f.tx, id, p)
	f.check(err)
	return saved
}
func (f projectFixture) create(code string, client any) string {
	f.Helper()
	p := f.save("", obj{"code": code, "name": "Test " + code, "id_client": client})
	return p["id"].(string)
}
func (f projectFixture) get(id string) obj {
	f.Helper()
	p, err := findProject(f.ctx, f.tx, projectKey{id: id})
	f.check(err)
	return p
}
func (f projectFixture) count(status string) int {
	f.Helper()
	n, err := countProjects(f.ctx, f.tx, projectFilter{status: status})
	f.check(err)
	return n
}
func (f projectFixture) rows(filter projectFilter) []obj {
	f.Helper()
	rows, err := filteredProjects(f.ctx, f.tx, filter)
	f.check(err)
	if len(rows) == 0 {
		f.Fatal("empty project list")
	}
	return rows
}

func checkProjects(t *testing.T, db *pgxpool.Pool) {
	const missing = "00000000-0000-0000-0000-000000000000"
	run := func(name string, test func(projectFixture)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			f := projectFixture{T: t, ctx: ctx, tx: tx}
			for code, dest := range map[string]*string{"PS-A": &f.client, "PS-B": &f.other} {
				f.check(tx.QueryRow(ctx, "INSERT INTO clients(code,name) VALUES($1,$1) RETURNING id::text", code).Scan(dest))
			}
			test(f)
		})
	}
	run("findByIdShouldReturnProject", func(f projectFixture) {
		id := f.create("PS1", nil)
		if p := f.get(id); p["id"] != id || p["code"] != "PS1" || p["name"] != "Test PS1" {
			f.Fatal(p)
		}
	})
	run("findByCodeShouldReturnProject", func(f projectFixture) {
		id := f.create("PS1", nil)
		p, err := findProject(f.ctx, f.tx, projectKey{code: "PS1"})
		f.check(err)
		if p["id"] != id || p["code"] != "PS1" {
			f.Fatal(p)
		}
	})
	for _, tc := range []struct {
		name, field string
		key         projectKey
	}{
		{"findByIdShouldThrowForInvalidId", "id", projectKey{id: missing}},
		{"findByCodeShouldThrowForInvalidCode", "code", projectKey{code: "INVALID-CODE"}},
	} {
		run(tc.name, func(f projectFixture) {
			_, err := findProject(f.ctx, f.tx, tc.key)
			if !errors.Is(err, errProjectMissing) || !strings.Contains(err.Error(), "with "+tc.field) {
				f.Fatalf("lookup: %v", err)
			}
		})
	}
	run("findAllShouldReturnPaginatedResults", func(f projectFixture) {
		before := f.count("")
		for i := 12; i > 0; i-- {
			f.create(fmt.Sprintf("PS%02d", i), nil)
		}
		all := f.rows(projectFilter{})
		if len(all) != before+12 || f.count("") != len(all) {
			f.Fatal(len(all))
		}
		for _, offset := range []int{0, 10} {
			page := f.rows(projectFilter{offset: offset, limit: 10})
			if len(page) != min(10, len(all)-offset) {
				f.Fatal(len(page))
			}
			for i, p := range page {
				if p["id"] != all[offset+i]["id"] {
					f.Fatal(p)
				}
			}
		}
	})
	for _, tc := range []struct {
		name  string
		limit int
	}{
		{"findByFiltersShouldFilterByStatus", 10}, {"findActiveProjectsShouldReturnOnlyActive", 0},
	} {
		run(tc.name, func(f projectFixture) {
			before := f.count("ACTIVE")
			f.create("PS1", nil)
			f.check(setProjectStatus(f.ctx, f.tx, f.create("PS2", nil), "COMPLETED"))
			f.check(setProjectStatus(f.ctx, f.tx, f.create("PS3", nil), "ARCHIVED"))
			rows := f.rows(projectFilter{status: "ACTIVE", limit: tc.limit})
			if f.count("ACTIVE") != before+1 {
				f.Fatal("active count")
			}
			for _, p := range rows {
				if p["status"] != "ACTIVE" {
					f.Fatal(p)
				}
			}
		})
	}
	for _, tc := range []struct {
		name  string
		limit int
	}{
		{"findByFiltersShouldFilterByClient", 10}, {"findByClientIdShouldReturnProjectsForClient", 0},
	} {
		run(tc.name, func(f projectFixture) {
			f.create("PS2", f.client)
			f.create("PS1", f.client)
			f.create("PS3", f.other)
			rows := f.rows(projectFilter{client: f.client, limit: tc.limit})
			if len(rows) != 2 || rows[0]["code"] != "PS1" || rows[1]["code"] != "PS2" {
				f.Fatal(rows)
			}
			for _, p := range rows {
				if p["id_client"] != f.client {
					f.Fatal(p)
				}
			}
		})
	}
	run("findByFiltersShouldSearchByName", func(f projectFixture) {
		f.create("PS1", nil)
		f.save("", obj{"code": "PS2", "name": "Unique Project Name XYZ"})
		rows := f.rows(projectFilter{search: "unique project", limit: 10})
		if len(rows) != 1 || rows[0]["name"] != "Unique Project Name XYZ" {
			f.Fatal(rows)
		}
	})
	run("createShouldSaveWithActiveStatus", func(f projectFixture) {
		p := f.save("", obj{"code": "PS1", "name": "Test", "status": "ARCHIVED"})
		if p["id"] == nil || p["status"] != "ACTIVE" {
			f.Fatal(p)
		}
	})
	run("createShouldPersistAllFields", func(f projectFixture) {
		p := obj{"name": "Test", "code": "PS1", "description": "Test description", "contract_value": "100000000.00", "budget_amount": "80000000.00", "start_date": "2026-01-01", "end_date": "2026-07-01"}
		got := f.get(f.save("", p)["id"].(string))
		for k, v := range p {
			if got[k] != v {
				f.Fatalf("%s: %v != %v", k, got[k], v)
			}
		}
	})
	run("createShouldAssociateWithClient", func(f projectFixture) {
		if p := f.get(f.create("PS1", f.client)); p["id_client"] != f.client {
			f.Fatal(p)
		}
	})
	for _, tc := range []struct {
		name   string
		update bool
	}{
		{"createShouldThrowForDuplicateCode", false}, {"updateShouldThrowForDuplicateCode", true},
	} {
		run(tc.name, func(f projectFixture) {
			original := f.create("PS1", nil)
			id := ""
			if tc.update {
				id = f.create("PS2", nil)
			}
			sp, err := f.tx.Begin(f.ctx)
			f.check(err)
			_, err = saveProject(f.ctx, sp, id, obj{"code": "PS1", "name": "Duplicate"})
			f.check(sp.Rollback(f.ctx))
			if err != errProjectCodeTaken {
				f.Fatalf("duplicate: %v", err)
			}
			if f.get(original)["name"] != "Test PS1" || id != "" && f.get(id)["code"] != "PS2" {
				f.Fatal("duplicate changed original")
			}
		})
	}
	run("createShouldThrowForNonExistentClient", func(f projectFixture) {
		if _, err := saveProject(f.ctx, f.tx, "", obj{"code": "PS1", "name": "Test", "id_client": missing}); err != errProjectClientMissing {
			f.Fatalf("client: %v", err)
		}
	})
	for _, tc := range []struct {
		name   string
		change func(projectFixture, obj)
	}{
		{"updateShouldModifyFields", func(_ projectFixture, p obj) {
			p["name"], p["description"], p["contract_value"] = "Updated Name", "Updated description", "200000000.00"
		}},
		{"updateShouldAllowChangingCode", func(_ projectFixture, p obj) { p["code"] = "PS2" }},
		{"updateShouldChangeClient", func(f projectFixture, p obj) { p["id_client"] = f.other }},
		{"updateShouldRemoveClientWhenNull", func(_ projectFixture, p obj) { p["id_client"] = nil }},
	} {
		run(tc.name, func(f projectFixture) {
			id := f.create("PS1", f.client)
			p := f.get(id)
			tc.change(f, p)
			f.save(id, p)
			got := f.get(id)
			for k, v := range p {
				if got[k] != v {
					f.Fatalf("%s: %v != %v", k, got[k], v)
				}
			}
		})
	}
	run("updateShouldThrowForNonExistentProject", func(f projectFixture) {
		if _, err := saveProject(f.ctx, f.tx, missing, obj{"code": "PS1", "name": "Test"}); err != errProjectMissing {
			f.Fatalf("update: %v", err)
		}
	})
	for _, tc := range []struct{ name, status string }{
		{"updateStatusShouldChangeStatus", "COMPLETED"}, {"archiveShouldSetStatusToArchived", "ARCHIVED"}, {"completeShouldSetStatusToCompleted", "COMPLETED"}, {"reactivateShouldSetStatusToActive", "ACTIVE"},
	} {
		run(tc.name, func(f projectFixture) {
			id := f.create("PS1", nil)
			if f.get(id)["status"] != "ACTIVE" {
				f.Fatal("initial status")
			}
			if tc.status == "ACTIVE" {
				f.check(setProjectStatus(f.ctx, f.tx, id, "ARCHIVED"))
				if f.get(id)["status"] != "ARCHIVED" {
					f.Fatal("archive")
				}
			}
			f.check(setProjectStatus(f.ctx, f.tx, id, tc.status))
			if got := f.get(id)["status"]; got != tc.status {
				f.Fatal(got)
			}
		})
	}
	run("updateStatusShouldThrowForNonExistent", func(f projectFixture) {
		if err := setProjectStatus(f.ctx, f.tx, missing, "COMPLETED"); err != errProjectMissing {
			f.Fatalf("status: %v", err)
		}
	})
	for _, tc := range []struct{ name, status string }{
		{"countByStatusShouldReturnCorrectCount", "COMPLETED"}, {"countActiveProjectsShouldReturnCorrectCount", "ARCHIVED"},
	} {
		run(tc.name, func(f projectFixture) {
			active, other := f.count("ACTIVE"), f.count(tc.status)
			f.create("PS1", nil)
			f.create("PS2", nil)
			f.check(setProjectStatus(f.ctx, f.tx, f.create("PS3", nil), tc.status))
			if f.count("ACTIVE") != active+2 || f.count(tc.status) != other+1 {
				f.Fatal("incorrect project counts")
			}
		})
	}
}
