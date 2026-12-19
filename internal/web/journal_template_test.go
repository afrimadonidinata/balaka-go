package web

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type templateFixture struct {
	*testing.T
	ctx  context.Context
	tx   pgx.Tx
	base journalTemplate
}

func (f templateFixture) check(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f templateFixture) save(id string, v journalTemplate) journalTemplate {
	f.Helper()
	saved, err := saveTemplate(f.ctx, f.tx, id, v)
	f.check(err)
	return saved
}
func (f templateFixture) get(id string) journalTemplate {
	f.Helper()
	item, err := findTemplate(f.ctx, f.tx, id)
	f.check(err)
	return item
}
func (f templateFixture) list(filter templateFilter) []journalTemplate {
	f.Helper()
	items, err := listTemplates(f.ctx, f.tx, filter)
	f.check(err)
	return items
}
func (f templateFixture) reject(err error, reason string) {
	f.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) {
		f.Fatalf("want %q, got %v", reason, err)
	}
}

func checkJournalTemplates(t *testing.T, db *pgxpool.Pool) {
	const system = "f5000000-0000-0000-0000-000000000001"
	const missing = "00000000-0000-0000-0000-000000000000"
	run := func(name string, test func(templateFixture)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			f := templateFixture{T: t, tx: tx, ctx: ctx}
			var accounts, codes []string
			f.check(tx.QueryRow(ctx, `SELECT array_agg(id::text ORDER BY account_code), array_agg(account_code::text ORDER BY account_code)
 FROM (SELECT id, account_code FROM chart_of_accounts
 WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code LIMIT 2) AS posting_accounts`).Scan(&accounts, &codes))
			if len(accounts) != 2 {
				t.Fatal("need two posting accounts")
			}
			f.base = journalTemplate{Name: "Unique Search Template XYZ", Category: "INCOME", Flow: "OPERATING", Kind: "SIMPLE", Description: "Test description", Lines: []journalTemplateLine{
				{Order: 1, Code: codes[0], Account: accounts[0], Position: "DEBIT", Formula: "amount"},
				{Order: 2, Code: codes[1], Account: accounts[1], Position: "CREDIT", Formula: "amount"},
			}}
			test(f)
		})
	}
	for _, tc := range []struct {
		name   string
		filter templateFilter
	}{
		{"findAllShouldReturnActiveTemplates", templateFilter{}},
		{"findByCategoryShouldFilterByCategory", templateFilter{Category: "INCOME"}},
		{"findByCategoryNullShouldReturnAllActive", templateFilter{Category: ""}},
		{"searchShouldFindByTemplateName", templateFilter{Search: "unique search", Limit: 10}},
		{"findAllWithLinesShouldReturnTemplatesWithLines", templateFilter{}},
	} {
		run(tc.name, func(f templateFixture) {
			active := f.save("", f.base)
			inactive := f.save("", f.base)
			f.check(setTemplateActive(f.ctx, f.tx, inactive.ID, false))
			items := f.list(tc.filter)
			found := false
			for _, v := range items {
				if !v.Active || v.ID == inactive.ID || v.Lines == nil {
					f.Fatal(v)
				}
				if tc.filter.Category != "" && v.Category != tc.filter.Category {
					f.Fatal(v.Name)
				}
				if v.ID == active.ID {
					found = true
					if !slices.Equal(f.base.Lines, v.Lines) {
						f.Fatal(v.Lines)
					}
				}
			}
			if !found || tc.filter.Search != "" && len(items) != 1 {
				f.Fatal("unexpected template list", len(items))
			}
		})
	}
	run("findByIdShouldReturnTemplate", func(f templateFixture) {
		v := f.save("", f.base)
		if got := f.get(v.ID); got.ID != v.ID || got.Name != v.Name {
			f.Fatal(got)
		}
	})
	run("findByIdShouldThrowForInvalidId", func(f templateFixture) {
		_, err := findTemplate(f.ctx, f.tx, missing)
		f.reject(err, "Template not found")
		if !errors.Is(err, pgx.ErrNoRows) {
			f.Fatal(err)
		}
	})
	run("findByIdWithLinesShouldReturnTemplateWithLines", func(f templateFixture) {
		v := f.get(f.save("", f.base).ID)
		if !slices.Equal(v.Lines, f.base.Lines) {
			f.Fatal(v.Lines)
		}
	})
	run("createShouldSaveTemplateWithLines", func(f templateFixture) {
		v := f.save("", f.base)
		if v.ID == "" || !slices.Equal(v.Lines, f.base.Lines) {
			f.Fatal(v)
		}
	})
	for _, tc := range []struct {
		name, reason string
		change       func(*journalTemplate)
	}{
		{"createShouldThrowForLessThanTwoLines", "at least 2 lines", func(v *journalTemplate) { v.Lines = v.Lines[:1] }},
		{"createShouldThrowForNoDebitLine", "at least one debit", func(v *journalTemplate) { v.Lines[0].Position = "CREDIT" }},
		{"createShouldThrowForNoCreditLine", "one debit and one credit", func(v *journalTemplate) { v.Lines[1].Position = "DEBIT" }},
		{"shouldRejectTemplateWithInvalidFormula", "Invalid formula", func(v *journalTemplate) { v.Lines[0].Formula = "invalid!!!formula" }},
		{"shouldRejectLineWithoutAccountAndWithoutHint", "no account and no accountHint", func(v *journalTemplate) { v.Lines[0].Account = "" }},
		{"shouldRejectTemplateWithDuplicateAccountHint", "Duplicate accountHint", func(v *journalTemplate) {
			for i := range v.Lines {
				v.Lines[i].Account = ""
				v.Lines[i].Hint = "cash"
			}
		}},
	} {
		run(tc.name, func(f templateFixture) {
			tc.change(&f.base)
			_, err := saveTemplate(f.ctx, f.tx, "", f.base)
			f.reject(err, tc.reason)
			if len(f.list(templateFilter{Search: f.base.Name})) != 0 {
				f.Fatal("invalid template saved")
			}
		})
	}
	run("updateShouldModifyFields", func(f templateFixture) {
		v := f.save("", f.base)
		v.Name, v.Description = "Updated Template Name", "Updated description"
		updated := f.save(v.ID, v)
		if updated.ID != v.ID || updated.Name != v.Name || updated.Description != v.Description || updated.Version != 2 {
			f.Fatal(updated)
		}
	})
	for _, tc := range []struct{ name, action string }{
		{"updateShouldThrowForSystemTemplate", "modify"}, {"deactivateShouldThrowForSystemTemplate", "deactivate"}, {"deleteShouldThrowForSystemTemplate", "delete"},
	} {
		run(tc.name, func(f templateFixture) {
			_, err := f.tx.Exec(f.ctx, "INSERT INTO journal_templates(id,template_name,category,cash_flow_category,is_system) VALUES($1,'Pembelian Persediaan','EXPENSE','OPERATING',true)", system)
			f.check(err)
			switch tc.action {
			case "modify":
				_, err = saveTemplate(f.ctx, f.tx, system, f.base)
			case "deactivate":
				err = setTemplateActive(f.ctx, f.tx, system, false)
			case "delete":
				err = deleteTemplate(f.ctx, f.tx, system)
			}
			f.reject(err, "Cannot "+tc.action+" system template")
			if got := f.get(system); !got.Active || !got.System || got.Name != "Pembelian Persediaan" {
				f.Fatal(got)
			}
		})
	}
	for _, name := range []string{"duplicateShouldCreateCopyWithNewName", "duplicateShouldCopyLines"} {
		run(name, func(f templateFixture) {
			v := f.save("", f.base)
			copy, err := duplicateTemplate(f.ctx, f.tx, v.ID, "Copy")
			f.check(err)
			if copy.ID == v.ID || copy.Name != "Copy" || copy.Category != v.Category || copy.System || !slices.Equal(copy.Lines, v.Lines) {
				f.Fatal(copy)
			}
		})
	}
	run("recordUsageShouldIncrementCount", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(recordTemplateUsage(f.ctx, f.tx, v.ID))
		if got := f.get(v.ID); got.Uses != v.Uses+1 || got.LastUsed == nil {
			f.Fatal(got)
		}
	})
	for _, tc := range []struct {
		name   string
		filter templateFilter
	}{
		{"findMostUsedShouldReturnOrderedByUsage", templateFilter{MostUsed: true}},
		{"findRecentlyUsedShouldReturnOrderedByLastUsed", templateFilter{Recent: true}},
	} {
		run(tc.name, func(f templateFixture) {
			a, b := f.save("", f.base), f.save("", f.base)
			for _, id := range []string{a.ID, a.ID, b.ID} {
				f.check(recordTemplateUsage(f.ctx, f.tx, id))
			}
			rows := f.list(tc.filter)
			if len(rows) < 2 {
				f.Fatal(len(rows))
			}
			for i, v := range rows {
				if tc.filter.Recent && v.LastUsed == nil {
					f.Fatal("unused template")
				}
				if i > 0 && (tc.filter.MostUsed && v.Uses > rows[i-1].Uses || tc.filter.Recent && v.LastUsed.After(*rows[i-1].LastUsed)) {
					f.Fatal("wrong order")
				}
			}
		})
	}
	for _, active := range []bool{false, true} {
		name := "deactivateShouldSetActiveFalse"
		if active {
			name = "activateShouldSetActiveTrue"
		}
		run(name, func(f templateFixture) {
			v := f.save("", f.base)
			f.check(setTemplateActive(f.ctx, f.tx, v.ID, false))
			if active {
				f.check(setTemplateActive(f.ctx, f.tx, v.ID, true))
			}
			if f.get(v.ID).Active != active {
				f.Fatal("wrong active flag")
			}
		})
	}
	run("deleteShouldRemoveTemplate", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(deleteTemplate(f.ctx, f.tx, v.ID))
		if _, err := findTemplate(f.ctx, f.tx, v.ID); !errors.Is(err, pgx.ErrNoRows) {
			f.Fatal(err)
		}
	})
	const tag = "jt47-alpha"
	run("addTagShouldAddTagToTemplate", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, " JT47-Alpha ", true))
		if !slices.Equal(f.get(v.ID).Tags, []string{tag}) {
			f.Fatal("tag not normalized")
		}
	})
	run("addTagShouldThrowForDuplicateTag", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, true))
		f.reject(changeTemplateTag(f.ctx, f.tx, v.ID, " JT47-ALPHA ", true), "Tag already exists")
	})
	run("removeTagShouldRemoveTagFromTemplate", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, true))
		if !slices.Contains(f.get(v.ID).Tags, tag) {
			f.Fatal("missing tag")
		}
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, false))
		if len(f.get(v.ID).Tags) != 0 {
			f.Fatal("tag not removed")
		}
	})
	run("findByTagShouldReturnMatchingTemplates", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, true))
		rows := f.list(templateFilter{Tag: " JT47-Alpha "})
		if len(rows) != 1 || rows[0].ID != v.ID {
			f.Fatal(rows)
		}
	})
	run("findByTagWithNonExistentTagShouldReturnEmptyList", func(f templateFixture) {
		if rows := f.list(templateFilter{Tag: "jt47-missing"}); len(rows) != 0 {
			f.Fatal(rows)
		}
	})
	run("getDistinctTagsShouldReturnUniqueTags", func(f templateFixture) {
		for range 2 {
			v := f.save("", f.base)
			for _, s := range []string{tag, "jt47-beta"} {
				f.check(changeTemplateTag(f.ctx, f.tx, v.ID, s, true))
			}
		}
		tags, err := templateTags(f.ctx, f.tx, "")
		f.check(err)
		if !slices.Contains(tags, tag) || !slices.Contains(tags, "jt47-beta") || len(slices.Compact(tags)) != len(tags) {
			f.Fatal(tags)
		}
	})
	run("searchTagsShouldFindByQuery", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, true))
		tags, err := templateTags(f.ctx, f.tx, "JT47-A")
		f.check(err)
		if !slices.Equal(tags, []string{tag}) {
			f.Fatal(tags)
		}
	})
	run("usedTemplatePreservesOriginalJournal", func(f templateFixture) {
		v := f.save("", f.base)
		f.check(changeTemplateTag(f.ctx, f.tx, v.ID, tag, true))
		id, err := createJournal(f.ctx, f.tx, posting{TransactionDate: "2026-02-10", TemplateID: v.ID, Amount: "1000", Description: "Template history"}, "wizard", "", false)
		f.check(err)
		v.Name = "Next version"
		updated := f.save(v.ID, v)
		if updated.ID == v.ID || updated.Version != 2 || updated.Uses != 1 || !slices.Contains(updated.Tags, tag) {
			f.Fatal(updated)
		}
		var original string
		f.check(f.tx.QueryRow(f.ctx, "SELECT id_journal_template::text FROM transactions WHERE id=$1", id).Scan(&original))
		if original != v.ID || f.get(original).Name != f.base.Name || len(f.list(templateFilter{Search: f.base.Name})) != 0 {
			f.Fatal("history changed")
		}
	})
}
