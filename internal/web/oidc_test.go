package web

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

// A local issuer exercises discovery, token exchange and real JWKS verification.
func testIssuer(t *testing.T) OIDCConfig {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	second, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var current atomic.Pointer[rsa.PrivateKey]
	current.Store(key)
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	issuer := srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &current.Load().PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" {
			w.WriteHeader(400)
			return
		}
		code := q.Get("nonce") + "." + q.Get("code_challenge")
		redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"state": {q.Get("state")}, "code": {code}}.Encode())
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		nonce, challenge, _ := strings.Cut(r.FormValue("code"), ".")
		if challenge != oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) {
			w.WriteHeader(400)
			return
		}
		claims := map[string]any{"iss": issuer, "sub": "test-sub", "aud": "balaka", "nonce": nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "groups": []string{"ADMIN"}}
		switch nonce {
		case "wrongIssuer":
			claims["iss"] = "https://other.invalid"
		case "wrongAudience":
			claims["aud"] = "other"
		case "wrongNonce":
			claims["nonce"] = "other"
		case "expired":
			claims["exp"] = 1
		case "wrongParty":
			claims["azp"] = "other"
		case "multi":
			claims["aud"] = []string{"balaka", "other"}
		}
		if nonce == "rotated" {
			current.Store(second)
		}
		payload, _ := json.Marshal(claims)
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: current.Load()}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
		if err != nil {
			t.Error(err)
			return
		}
		signed, err := signer.Sign(payload)
		if err != nil {
			t.Error(err)
			return
		}
		raw, err := signed.CompactSerialize()
		if err != nil {
			t.Error(err)
			return
		}
		if nonce == "invalidSignature" {
			raw += "abcd"
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id_token": raw, "access_token": rand.Text(), "token_type": "Bearer"})
	})
	return OIDCConfig{Mode: "hybrid", Issuer: issuer, Origin: "https://localhost", ClientID: "balaka", Secret: rand.Text(), transport: srv.Client().Transport}
}

func TestOIDCValidation(t *testing.T) {
	c := testIssuer(t)
	if c.validate() != nil {
		t.Fatal("configuration")
	}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: c.transport})
	f, err := c.discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, nonce := range []string{"wrongIssuer", "wrongAudience", "wrongNonce", "expired", "wrongParty", "multi", "invalidSignature", "valid", "rotated"} {
		f.nonce = nonce
		q := url.Values{"code": {nonce + "." + oauth2.S256ChallengeFromVerifier(f.verifier)}, "state": {f.state}}
		sub, err := f.subject(ctx, q)
		if (err == nil) != (nonce == "valid" || nonce == "rotated") || err == nil && sub != "test-sub" {
			t.Fatalf("unexpected %s result", nonce)
		}
	}
	for _, q := range []url.Values{{"code": {"x"}}, {"error": {"access_denied"}, "state": {f.state}}, {"state": {f.state, f.state}}} {
		if _, err := f.subject(ctx, q); err == nil {
			t.Fatal("invalid callback accepted")
		}
	}
	f.expires = time.Now().Add(-time.Second)
	if _, err := f.subject(ctx, url.Values{"state": {f.state}, "code": {"rotated." + oauth2.S256ChallengeFromVerifier(f.verifier)}}); err == nil {
		t.Fatal("expired state")
	}
	timeout, cancel := context.WithTimeout(ctx, 0)
	defer cancel()
	if _, err := c.discover(timeout); err == nil {
		t.Fatal("discovery timeout")
	}
	c.Issuer = "http://example.org"
	if c.validate() == nil {
		t.Fatal("insecure issuer")
	}
}

func oidcIntegration(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	h, err := New(ctx, db, cfg)
	if err != nil || submit(h, "it-service") != 303 {
		t.Fatal("setup", err)
	}
	cfg.Setup = false
	cfg.AutoSetup = true
	cfg.OIDC = testIssuer(t)
	cfg.OIDC.Mode = "sso"
	if _, err := New(ctx, db, cfg); err == nil {
		t.Fatal("unlinked admin")
	}
	cfg.OIDC.Mode = "hybrid"

	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	cfg.OIDC.Origin = "https://" + srv.Listener.Addr().String()
	srv.Config.Handler, err = New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv.StartTLS()
	if os.Getenv("BROWSER_TESTS") == "1" {
		cmd := exec.CommandContext(ctx, "node", "../../browser/oidc.mjs", srv.URL)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("browser %s %v", out, err)
		}
	}
	s := Server{db: db, cfg: cfg}
	var admin string
	if err := db.QueryRow(ctx, "SELECT id::text FROM users WHERE username='wizard'").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM oidc_links"); err != nil {
		t.Fatal(err)
	}
	_, proof, err := s.resolveIdentity(ctx, "same")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.changeLink(ctx, admin, "wizard", proof, "") }()
	}
	if (<-results == nil) == (<-results == nil) {
		t.Fatal("approval must succeed exactly once")
	}
	u, p, err := s.resolveIdentity(ctx, "same")
	if err != nil || p != "" || u.id != admin {
		t.Fatal("identity mismatch")
	}
	if s.changeLink(ctx, admin, "", "", u.link) == nil {
		t.Fatal("self revocation")
	}
	checkIdentityAccess(t, &s, admin)
	s.cfg.OIDC.Issuer += "/other"
	if _, p, err := s.resolveIdentity(ctx, "same"); err != nil || p == "" {
		t.Fatal("cross issuer access")
	}
	cfg.OIDC.Mode = "sso"
	h, err = New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := authFixture{t: t, h: h, db: db}
	f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 403)
	for _, path := range []string{"/forgot-password", "/reset-password", "/auth/oidc/callback"} {
		f.send("GET", path, "", 403)
	}
	if strings.Contains(f.send("GET", "/login", "", 200).Body.String(), "btn-login") {
		t.Fatal("local login visible")
	}
}

func checkIdentityAccess(t *testing.T, s *Server, admin string) {
	ctx := t.Context()
	var auditor string
	err := s.db.QueryRow(ctx, `WITH added AS (
 INSERT INTO users(id,username,password,full_name) VALUES(gen_random_uuid(),'readonly','disabled','Reader') RETURNING id)
 INSERT INTO user_roles(id,id_user,role,created_by) SELECT gen_random_uuid(),id,'AUDITOR','test' FROM added RETURNING id_user::text`).Scan(&auditor)
	if err != nil {
		t.Fatal(err)
	}
	_, proof, err := s.resolveIdentity(ctx, "reader")
	if err != nil || s.changeLink(ctx, admin, "readonly", proof, "") != nil {
		t.Fatal("approval")
	}
	u, p, err := s.resolveIdentity(ctx, "reader")
	if err != nil || p != "" || u.id != auditor {
		t.Fatal("link")
	}
	req := httptest.NewRequest("GET", "/settings/identities", nil)
	_, roles, _, _, err := s.sessionIdentity(req, u)
	if err != nil || len(roles) != 1 || roles[0] != "AUDITOR" {
		t.Fatal("local roles")
	}
	w := httptest.NewRecorder()
	s.links(w, req, u, roles)
	if w.Code != 403 {
		t.Fatal("auditor access")
	}
	if _, err = s.db.Exec(ctx, "UPDATE users SET active=false WHERE id=$1", auditor); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err = s.sessionIdentity(req, u); err == nil {
		t.Fatal("inactive user session")
	}
	if _, err = s.db.Exec(ctx, "UPDATE users SET active=true WHERE id=$1", auditor); err != nil {
		t.Fatal(err)
	}
	if err := s.changeLink(ctx, admin, "", "", u.link); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err = s.sessionIdentity(req, u); err == nil {
		t.Fatal("revoked session")
	}
}

func TestOIDCProxyCookies(t *testing.T) {
	for _, mode := range []string{"hybrid", "sso"} {
		s := Server{cfg: Config{OIDC: OIDCConfig{Mode: mode}}}
		req := httptest.NewRequest(http.MethodGet, "http://app:10000/login", nil)
		w := httptest.NewRecorder()
		for _, name := range []string{flowCookie, "sid", "csrf"} {
			s.cookie(w, req, name, rand.Text(), 300)
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 3 {
			t.Fatal("cookies missing")
		}
		for _, c := range cookies {
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
				t.Fatal("unsafe proxy cookie", c.Name)
			}
		}
	}
}
