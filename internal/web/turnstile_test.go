package web

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type challengeTransport string

func (secret challengeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "POST" || r.URL.String() != siteVerify || r.PostFormValue("secret") != string(secret) || len(r.PostForm) != 2 {
		return nil, context.Canceled
	}
	status := 200
	body := `{"success":true,"action":"login","hostname":"127.0.0.1"}`
	switch r.PostFormValue("response") {
	case "accepted":
	case "timeout":
		return nil, context.DeadlineExceeded
	case "failure":
		status = 503
	case "malformed":
		body = "{}!"
	case "other-action":
		body = strings.Replace(body, "login", "signup", 1)
	case "other-host":
		body = strings.Replace(body, "127.0.0.1", "example.org", 1)
	default:
		body = `{"success":false}`
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestTurnstile(t *testing.T) {
	for _, c := range []TurnstileConfig{{SiteKey: "one"}, {SecretKey: rand.Text()}} {
		if c.configure("") == nil {
			t.Fatal("partial configuration")
		}
	}
	key := rand.Text()
	c := TurnstileConfig{SiteKey: "public", SecretKey: key, transport: challengeTransport(key)}
	if err := c.configure("https://127.0.0.1:8443"); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", strings.Repeat("x", 2049), "bad", "timeout", "failure", "malformed", "other-action", "other-host", "accepted"} {
		r := httptest.NewRequest("POST", "https://example.org/login", nil)
		r.PostForm = url.Values{"cf-turnstile-response": {token}, "password": {"ignored"}}
		if c.verify(r) != (token == "accepted") {
			t.Fatal("unexpected verification result", len(token))
		}
	}
}

func checkTurnstile(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	h, err := New(ctx, db, cfg)
	if err != nil || submit(h, "it-service") != 303 {
		t.Fatal("setup", err)
	}
	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	cfg.Setup = false
	cfg.OIDC = testIssuer(t)
	cfg.OIDC.Origin = "https://" + srv.Listener.Addr().String()
	key := rand.Text()
	// Simulate upgrading a pre-settings installation in the disposable test database.
	if _, err := db.Exec(ctx, "DROP TABLE balaka_login_security"); err != nil {
		t.Fatal(err)
	}
	cfg.Turnstile = TurnstileConfig{SiteKey: "public", SecretKey: key, transport: challengeTransport(key)}
	srv.Config.Handler, err = New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if strings.Contains(w.Body.String(), key) || !strings.Contains(w.Body.String(), `data-sitekey="public"`) {
		t.Fatal("unexpected widget configuration")
	}
	srv.StartTLS()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/oidc.mjs", srv.URL, "turnstile").CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
}
