package web

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTemplatePreferences(t *testing.T, db *pgxpool.Pool) {
	run := func(name string, check func(*testing.T, templatePreferences, string)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			p, err := preferencesFor(ctx, tx, "wizard")
			if err != nil {
				t.Fatal(err)
			}
			var id string
			if err = tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name='Setoran Modal'").Scan(&id); err != nil {
				t.Fatal(err)
			}
			check(t, p, id)
		})
	}
	toggle := func(t *testing.T, p templatePreferences, id string, want bool) {
		t.Helper()
		got, err := p.toggle(t.Context(), id)
		if err != nil || got != want {
			t.Fatalf("favorite %v, want %v: %v", got, want, err)
		}
	}
	use := func(t *testing.T, p templatePreferences, id string) {
		t.Helper()
		if err := p.recordUsage(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(t *testing.T, p templatePreferences, group string, limit int, id string) {
		t.Helper()
		items, err := p.templates(t.Context(), group, limit)
		if err != nil || len(items) != 1 || items[0].ID != id {
			t.Fatalf("%s: expected only %s, got %v (%v)", group, id, items, err)
		}
	}
	run("shouldToggleFavoriteOnFirstTime", func(t *testing.T, p templatePreferences, id string) { toggle(t, p, id, true) })
	run("shouldToggleFavoriteOff", func(t *testing.T, p templatePreferences, id string) { toggle(t, p, id, true); toggle(t, p, id, false) })
	for i, name := range []string{"shouldRecordUsageFirstTime", "shouldRecordUsageIncrement"} {
		run(name, func(t *testing.T, p templatePreferences, id string) {
			for range i + 1 {
				use(t, p, id)
			}
			v, err := p.get(t.Context(), id)
			if err != nil || v == nil || v.Uses != i+1 || v.LastUsed == nil || v.Favorite {
				t.Fatal(v, err)
			}
		})
	}
	run("shouldGetFavorites", func(t *testing.T, p templatePreferences, id string) {
		toggle(t, p, id, true)
		expect(t, p, "favorites", 0, id)
	})
	run("shouldGetFavoriteTemplateIds", func(t *testing.T, p templatePreferences, id string) {
		toggle(t, p, id, true)
		ids, err := p.favoriteIDs(t.Context())
		if err != nil || !ids[id] {
			t.Fatal(ids, err)
		}
	})
	run("shouldCheckIsFavorite", func(t *testing.T, p templatePreferences, id string) {
		for _, want := range []bool{false, true} {
			if want {
				toggle(t, p, id, true)
			}
			v, err := p.get(t.Context(), id)
			if err != nil || (v != nil && v.Favorite) != want {
				t.Fatal(v, err)
			}
		}
	})
	run("shouldGetRecentlyUsed", func(t *testing.T, p templatePreferences, id string) { use(t, p, id); expect(t, p, "recent", 5, id) })
	run("shouldGetMostUsed", func(t *testing.T, p templatePreferences, id string) { use(t, p, id); expect(t, p, "most", 5, id) })
	run("shouldThrowWhenUserNotFound", func(t *testing.T, p templatePreferences, id string) {
		_, err := preferencesFor(t.Context(), p.tx, "nonexistent-user")
		if !errors.Is(err, pgx.ErrNoRows) || !strings.Contains(err.Error(), "User not found") {
			t.Fatal(err)
		}
	})
	run("shouldThrowWhenTemplateNotFound", func(t *testing.T, p templatePreferences, id string) {
		_, err := p.toggle(t.Context(), "00000000-0000-0000-0000-000000000000")
		if !errors.Is(err, pgx.ErrNoRows) || !strings.Contains(err.Error(), "Template not found") {
			t.Fatal(err)
		}
	})
	run("shouldReturnEmptyOptionalForNonExistentPreference", func(t *testing.T, p templatePreferences, id string) {
		v, err := p.get(t.Context(), id)
		if err != nil || v != nil {
			t.Fatal(v, err)
		}
	})
	run("personalRankingAndIsolation", func(t *testing.T, p templatePreferences, id string) {
		ctx := t.Context()
		var other string
		if err := p.tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name='Bayar Beban Sewa'").Scan(&other); err != nil {
			t.Fatal(err)
		}
		use(t, p, id)
		toggle(t, p, id, true)
		use(t, p, id)
		use(t, p, other)
		expect(t, p, "most", 1, id)
		expect(t, p, "recent", 1, other)
		expect(t, p, "favorites", 0, id)
		if _, err := p.tx.Exec(ctx, "INSERT INTO users(id,username,password,full_name) VALUES(gen_random_uuid(),'pref-test','unused','Test')"); err != nil {
			t.Fatal(err)
		}
		second, err := preferencesFor(ctx, p.tx, "pref-test")
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range []string{"favorites", "recent", "most"} {
			items, err := second.templates(ctx, group, 5)
			if err != nil || len(items) != 0 {
				t.Fatal(group, items, err)
			}
		}
		if _, err := p.tx.Exec(ctx, "UPDATE journal_templates SET active=false WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		expect(t, p, "most", 5, other)
	})
}
