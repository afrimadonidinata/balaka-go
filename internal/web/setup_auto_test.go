package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkAutoSetup(t *testing.T, db *pgxpool.Pool, cfg Config, get func(http.Handler, string) *httptest.ResponseRecorder, reset func()) {
	ctx := t.Context()
	cfg.Setup = false
	cfg.AutoSetup = true
	start := func() http.Handler {
		t.Helper()
		h, err := New(ctx, db, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	run := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	locked := func(h http.Handler) {
		t.Helper()
		if get(h, "/setup").Code != 404 || submit(h, "it-service") != 404 || get(h, "/login").Code != 200 {
			t.Fatal("setup still open or login unavailable")
		}
	}
	first, second := start(), start()
	hybrid := cfg
	hybrid.OIDC = testIssuer(t)
	hybrid.OIDC.Mode = "hybrid"
	if _, err := New(ctx, db, hybrid); err == nil {
		t.Fatal("SSO allowed during first run")
	}
	if get(first, "/login").Header().Get("Location") != "/setup" || get(first, "/setup").Code != 200 || submit(first, "invalid") != 400 {
		t.Fatal("initial routing")
	}
	// Fail after seeding, before the new administrator can commit.
	run("ALTER TABLE users ADD CONSTRAINT reject_wizard CHECK(username <> 'wizard')")
	if submit(first, "it-service") != 500 {
		t.Fatal("expected setup rollback")
	}
	run("ALTER TABLE users DROP CONSTRAINT reject_wizard")
	if get(first, "/setup").Code != 200 {
		t.Fatal("failed attempt locked setup")
	}
	results := make(chan int, 2)
	for _, h := range []http.Handler{first, second} {
		go func() { results <- submit(h, "it-service") }()
	}
	for range 2 {
		if code := <-results; code != 303 && code != 404 {
			t.Fatal(code)
		}
	}
	f := authFixture{t: t, db: db}
	if f.scalar(`SELECT concat((SELECT count(*) FROM users),(SELECT count(*) FROM user_roles WHERE role='ADMIN'),(SELECT count(*) FROM balaka_setup))`) != "111" {
		t.Fatal("expected one admin and one setup record")
	}
	locked(first)
	locked(second)
	locked(start())
	// Simulate a pre-0.3.1 installation with users but no Go setup metadata.
	run("DROP TABLE public.balaka_setup")
	locked(start())
	if f.scalar("SELECT count(*)::text FROM balaka_setup") != "1" {
		t.Fatal("upgrade not sealed")
	}
	run("TRUNCATE users CASCADE")
	if _, err := New(ctx, db, cfg); err == nil {
		t.Fatal("lost users reopened setup")
	}
	reset()
	legacy := cfg
	legacy.AutoSetup = false
	legacy.Setup = true
	h, err := New(ctx, db, legacy)
	if err != nil || submit(h, "it-service") != 303 {
		t.Fatal("manual setup", err)
	}
	locked(start())
}
