package web

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func testRecovery(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	var links []string
	cfg.SendReset = func(to, token string) error {
		if to != "worker@example.test" {
			t.Fatal("wrong recipient")
		}
		links = append(links, token)
		return nil
	}
	handler, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string, values url.Values) *httptest.ResponseRecorder {
		method := "GET"
		if values != nil {
			method = "POST"
			values.Set("_csrf", "csrf")
		}
		r := httptest.NewRequest(method, path, strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "csrf", Value: "csrf"})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, r)
		return res
	}
	for _, address := range []string{"unknown@example.test", "WORKER@example.test", "worker@example.test"} {
		res := request("/forgot-password", url.Values{"email": {address}})
		if res.Header().Get("Location") != "/forgot-password?sent" {
			t.Fatal("inconsistent reset response")
		}
	}
	if len(links) != 2 {
		t.Fatal("incorrect delivery count")
	}
	check := func(token, message string) {
		t.Helper()
		res := request("/reset-password?token="+token, nil)
		if res.Code != 400 || !strings.Contains(res.Body.String(), message) {
			t.Fatal("missing reset error", message)
		}
	}
	check("invalid", "tidak valid")
	check(links[0], "digantikan")
	if _, err = db.Exec(ctx, "UPDATE password_reset_tokens SET expires_at=now()-interval '1 minute' WHERE token_hash=$1", digest(links[1])); err != nil {
		t.Fatal(err)
	}
	check(links[1], "kedaluwarsa")
	if _, err = db.Exec(ctx, `INSERT INTO device_tokens(id_user,token_hash,client_id) SELECT id,'fixture','test' FROM users WHERE username='worker'`); err != nil {
		t.Fatal(err)
	}
	request("/forgot-password", url.Values{"email": {"worker@example.test"}})
	if len(links) != 3 {
		t.Fatal("missing delivery")
	}
	if request("/forgot-password", url.Values{"email": {"worker@example.test"}}).Code != 429 {
		t.Fatal("reset throttle")
	}
	reset := func(password string) *httptest.ResponseRecorder {
		return request("/reset-password", url.Values{"token": {links[2]}, "newPassword": {password}, "confirmPassword": {password}})
	}
	if !strings.Contains(reset("weak").Body.String(), "minimal 12") {
		t.Fatal("weak password accepted")
	}
	if reset("Recovered!2345").Header().Get("Location") != "/login?reset" {
		t.Fatal("reset failed")
	}
	check(links[2], "sudah dipakai")
	var active int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM device_tokens WHERE revoked_at IS NULL").Scan(&active); err != nil || active != 0 {
		t.Fatal("unrevoked device", err)
	}
	login := func(password string) int {
		return request("/login", url.Values{"username": {"worker"}, "password": {password}}).Code
	}
	if login("Recovered!2345") != 303 {
		t.Fatal("reset credentials refused")
	}
	for range 5 {
		if login("wrong") != 401 {
			t.Fatal("failed login status")
		}
	}
	if login("Recovered!2345") != 429 {
		t.Fatal("lockout missing")
	}
}

func browserRecovery(t *testing.T, db *pgxpool.Pool, cfg Config) {
	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	t.Setenv("APP_PROFILE", "test")
	t.Setenv("APP_MAILDEV", "true")
	t.Setenv("APP_PASSWORD_RESET_ENABLED", "true")
	t.Setenv("APP_BASE_URL", "http://"+srv.Listener.Addr().String())
	t.Setenv("APP_PASSWORD_RESET_FROM", "reset@example.test")
	t.Setenv("SPRING_MAIL_HOST", "127.0.0.1")
	t.Setenv("SPRING_MAIL_PORT", os.Getenv("MAILDEV_SMTP_PORT"))
	t.Setenv("APP_SMTP_AUTH", "false")
	sender, err := ResetSender()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SendReset = sender
	srv.Config.Handler, err = New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv.Start()
	cmd := exec.CommandContext(t.Context(), "node", "../../browser/recovery.mjs", srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser recovery: %s %v", out, err)
	}
}
