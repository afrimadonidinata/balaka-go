package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRememberConfig(t *testing.T) {
	c, err := ParseRemember("", "", "")
	if err != nil || !c.Enabled || !c.RequireMFA || c.Duration != 168*time.Hour {
		t.Fatal(c, err)
	}
	for _, d := range []string{"0", "-1h", "721h", "0.5s", "invalid"} {
		if _, err := ParseRemember("", d, ""); err == nil {
			t.Fatal(d)
		}
	}
	if _, err := ParseRemember("yes", "", ""); err == nil {
		t.Fatal("accepted invalid flag")
	}
}

func checkRemember(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	cfg.Remember = RememberConfig{Enabled: true, Duration: 168 * time.Hour}
	restart := func() http.Handler {
		h, e := New(ctx, db, cfg)
		if e != nil {
			t.Fatal(e)
		}
		return h
	}
	h := restart()
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	cfg.Setup = false
	cookies := map[string]string{"csrf": "x"}
	request := func(path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if form != nil {
			method = "POST"
			form.Set("_csrf", cookies["csrf"])
		}
		r := httptest.NewRequest(method, "https://example.test"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, v := range cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			cookies[c.Name] = c.Value
			if c.Name == rememberCookie && c.Value != "" && (!c.Secure || !c.HttpOnly || c.MaxAge > 604800 || c.MaxAge <= 0 || c.SameSite != http.SameSiteLaxMode) {
				t.Fatal("cookie attributes")
			}
		}
		if w.Code >= 500 {
			t.Fatalf("%s failed %d", path, w.Code)
		}
		return w
	}
	login := func() {
		t.Helper()
		if request("/login", url.Values{"username": {"wizard"}, "password": {"wizardpass123"}, "remember": {"on"}}).Code != 303 {
			t.Fatal("login")
		}
	}
	login()
	raw := cookies[rememberCookie]
	if raw == "" {
		t.Fatal("missing token")
	}
	// A guessed public device ID must not grant access across accounts.
	var foreign string
	if err := db.QueryRow(ctx, `WITH other AS (
 INSERT INTO users(id,username,password,full_name) SELECT gen_random_uuid(),'other',password,'Other' FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO balaka_remember(user_id,digest,stamp,agent,expires_at)
 SELECT id,uuid_send(gen_random_uuid()),'','test',now()+interval '1 hour' FROM other RETURNING id::text`).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if request("/settings/sessions", url.Values{"device": {foreign}}).Code != 404 {
		t.Fatal("cross-user revocation")
	}
	var exists bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM balaka_remember WHERE id=$1)", foreign).Scan(&exists); err != nil || !exists {
		t.Fatal("other device disappeared", err)
	}
	var expires time.Time
	if err := db.QueryRow(ctx, "SELECT expires_at FROM balaka_remember WHERE digest=$1", tokenHash(raw)).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	h = restart()
	if request("/login", nil).Header().Get("Location") != "/dashboard" || cookies[rememberCookie] == raw {
		t.Fatal("restart rotation")
	}
	next := cookies[rememberCookie]
	if request("/dashboard", nil).Code != 200 || request("/settings/mfa", nil).Header().Get("Location") != "/login?reauth" || request("/settings/security", nil).Header().Get("Location") != "/login?reauth" {
		t.Fatal("restored access")
	}
	var unchanged bool
	if err := db.QueryRow(ctx, "SELECT expires_at=$1 FROM balaka_remember WHERE digest=$2", expires, tokenHash(next)).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("expiry extended", err)
	}
	delete(cookies, "sid")
	cookies[rememberCookie] = raw
	if request("/dashboard", nil).Header().Get("Location") != "/login" {
		t.Fatal("replay")
	}
	cookies[rememberCookie] = next
	request("/logout", url.Values{})
	cookies[rememberCookie] = next
	if request("/dashboard", nil).Header().Get("Location") != "/login" {
		t.Fatal("logout replay")
	}
	login()
	if _, err := db.Exec(ctx, "UPDATE balaka_remember SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	delete(cookies, "sid")
	if request("/dashboard", nil).Header().Get("Location") != "/login" {
		t.Fatal("expiry")
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		srv := httptest.NewTLSServer(h)
		defer srv.Close()
		if out, err := exec.CommandContext(ctx, "node", "../../browser/remember.mjs", srv.URL).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	cfg.Remember.RequireMFA = true
	h = restart()
	login()
	if cookies[rememberCookie] != "" {
		t.Fatal("issued without MFA")
	}
	secret := security.RandomBase32(20)
	encrypted, err := security.Seal(cfg.Key, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "UPDATE users SET mfa_enabled=true,mfa_secret=$1 WHERE username='wizard'", encrypted); err != nil {
		t.Fatal(err)
	}
	login()
	if cookies[rememberCookie] != "" {
		t.Fatal("issued before verify")
	}
	code, err := security.TOTP(secret, time.Now().Unix()/30)
	if err != nil {
		t.Fatal(err)
	}
	if request("/mfa-verify", url.Values{"code": {code}}).Code != 303 || cookies[rememberCookie] == "" {
		t.Fatal("verified issuance")
	}
	h = restart()
	for _, path := range []string{"/", "/login", "/dashboard"} {
		delete(cookies, "sid")
		previous := cookies[rememberCookie]
		if request(path, nil).Header().Get("Location") != "/dashboard" || request("/dashboard", nil).Code != 200 || cookies[rememberCookie] == previous {
			t.Fatal("expected direct MFA-verified restoration", path)
		}
		if request("/settings/security", nil).Header().Get("Location") != "/login?reauth" {
			t.Fatal("sensitive settings require fresh login")
		}
	}
	delete(cookies, "sid")
	if _, err = db.Exec(ctx, "UPDATE balaka_remember SET mfa_verified=false WHERE digest=$1", tokenHash(cookies[rememberCookie])); err != nil {
		t.Fatal(err)
	}
	if request("/dashboard", nil).Header().Get("Location") != "/login" {
		t.Fatal("accepted token without proof of MFA")
	}
	if _, err = db.Exec(ctx, "UPDATE balaka_remember SET mfa_verified=true WHERE digest=$1", tokenHash(cookies[rememberCookie])); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "UPDATE users SET credentials_changed_at=clock_timestamp() WHERE username='wizard'"); err != nil {
		t.Fatal(err)
	}
	delete(cookies, "sid")
	if request("/dashboard", nil).Header().Get("Location") != "/login" {
		t.Fatal("stale credentials")
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		secret = security.RandomBase32(20)
		encrypted, err = security.Seal(cfg.Key, secret)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, "UPDATE users SET mfa_secret=$1,mfa_last_used_step=NULL WHERE username='wizard'", encrypted); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewTLSServer(h)
		defer srv.Close()
		code, err = security.TOTP(secret, time.Now().Unix()/30)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "node", "../../browser/remember_mfa.mjs", srv.URL)
		cmd.Stdin = strings.NewReader(code)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}

}
