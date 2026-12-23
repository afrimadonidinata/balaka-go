package web

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkLoginSecurity(t *testing.T, db *pgxpool.Pool, cfg Config) {
	const path = "/settings/security"
	const login = "_csrf=testcsrf&username=wizard&password=wizardpass123"
	ctx := t.Context()
	f := journalFixture(t, db, cfg)
	for _, c := range f.send("POST", "/login", login, 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	if f.sid == "" || !sensitivePath(path) {
		t.Fatal("expected authenticated sensitive settings")
	}
	if _, err := db.Exec(ctx, `WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'auth-AUDITOR',password,'Audit',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'AUDITOR' FROM u`); err != nil {
		t.Fatal(err)
	}
	auditor := *f
	auditor.sid = ""
	auditor.login("AUDITOR")
	auditor.send("GET", path, "", 403)
	secret := rand.Text()
	body := "_csrf=testcsrf&revision=0&enabled=on&siteKey=public&secretKey=" + secret
	auditor.send("POST", path, body, 403)
	f.send("POST", path, strings.Replace(body, "testcsrf", "wrong", 1), 403)
	f.send("POST", path, "_csrf=testcsrf&revision=0&enabled=on&siteKey=public", 400)
	state := func() string { return f.scalar("SELECT row_to_json(s)::text FROM balaka_login_security s") }
	if strings.Contains(state(), secret) || f.scalar("SELECT revision::text FROM balaka_login_security") != "0" {
		t.Fatal("unauthorized mutation")
	}
	f.send("POST", path, body, 303)
	encrypted := func() string { return f.scalar("SELECT secret_enc FROM balaka_login_security") }
	sealed := encrypted()
	plain, err := security.Open(cfg.Key, sealed)
	if err != nil || plain != secret || strings.Contains(state(), secret) {
		t.Fatal("encrypted storage")
	}
	for _, url := range []string{path, "/login"} {
		html := f.send("GET", url, "", 200).Body.String()
		if strings.Contains(html, secret) || strings.Contains(html, sealed) || !strings.Contains(html, "public") {
			t.Fatal("unexpected HTML", url)
		}
	}
	f.send("POST", "/login", login, 403)
	f.send("POST", path, body, 409)
	f.send("POST", path, "_csrf=testcsrf&revision=1&enabled=on&siteKey=changed", 400)
	f.send("POST", path, "_csrf=testcsrf&revision=1&siteKey=public", 303)
	if encrypted() != sealed {
		t.Fatal("blank secret replaced stored value")
	}
	cfg.Setup = false
	cfg.Turnstile = TurnstileConfig{SiteKey: "ignored", SecretKey: rand.Text()}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	other := &authFixture{t: t, h: h, db: db}
	if strings.Contains(other.send("GET", "/login", "", 200).Body.String(), "cf-turnstile") {
		t.Fatal("env re-enabled protection")
	}
	other.send("POST", "/login", login, 303)
	rotated := rand.Text()
	f.send("POST", path, "_csrf=testcsrf&revision=2&enabled=on&siteKey=changed&secretKey="+rotated, 303)
	if got, e := security.Open(cfg.Key, encrypted()); e != nil || got != rotated {
		t.Fatal("secret rotation")
	}
	other.send("POST", "/login", login, 403)
	logs := f.scalar("SELECT string_agg(details,',') FROM security_audit_logs WHERE event_type='TURNSTILE_SETTINGS'")
	if !strings.Contains(logs, "enabled=false") || strings.Contains(logs, secret) || strings.Contains(logs, rotated) {
		t.Fatal("unsafe audit")
	}
	if _, err := db.Exec(ctx, "UPDATE balaka_login_security SET secret_enc='ENC:broken'"); err != nil {
		t.Fatal(err)
	}
	other.send("POST", "/login", login, 503)
	other.send("GET", "/auth/oidc/login", "", 503)
}
