package web

import (
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func browserMFA(t *testing.T, db *pgxpool.Pool, cfg Config) {
	cfg.RequiredRoles = nil
	h, err := New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	cmd := exec.CommandContext(t.Context(), "node", "../../browser/mfa.mjs", srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser MFA: %s %v", out, err)
	}
	var ok bool
	err = db.QueryRow(t.Context(), `SELECT mfa_enabled AND mfa_secret LIKE 'ENC:%' AND
 (SELECT count(*) FROM user_mfa_recovery_codes WHERE id_user=u.id AND used_at IS NOT NULL)=1
 FROM users u WHERE username='wizard'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("MFA persistence", err)
	}
}

func TestMFAConfiguration(t *testing.T) {
	s := Server{cfg: Config{RequiredRoles: []string{"ADMIN", "OWNER"}}}
	if !s.required([]string{"ADMIN"}) || !s.required([]string{"OWNER"}) || s.required([]string{"STAFF"}) {
		t.Fatal("role requirement")
	}
	if _, err := New(t.Context(), nil, Config{RequiredRoles: []string{"ADMIN", "ADMN"}}); err == nil || !strings.Contains(err.Error(), "ADMN") {
		t.Fatal("unknown MFA role", err)
	}
	if _, err := s.startEnrollment(false); err == nil || !strings.Contains(err.Error(), "APP_ENCRYPTION_KEY") {
		t.Fatal("missing key", err)
	}
}

func TestMFASettingsUnavailable(t *testing.T) {
	s := Server{}
	w := httptest.NewRecorder()
	s.mfa(w, httptest.NewRequest("GET", "/settings/mfa", nil), session{}, "worker", false, false)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "mfa-unavailable") || !strings.Contains(body, "worker") || strings.Contains(body, "mfa-secret") || strings.Contains(body, "mfa-required-notice") || strings.Contains(body, "mfa-remaining-recovery") {
		t.Fatal("unexpected unavailable MFA settings")
	}
}

func optionalFactor(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	cfg.MFAMaxAttempts = 3
	s := &Server{cfg: cfg, db: db, sessions: map[string]session{}}
	var u session
	var admin string
	if err := db.QueryRow(ctx, "SELECT id::text FROM users WHERE username='wizard'").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	load := func() {
		if err := db.QueryRow(ctx, "SELECT id::text,coalesce(credentials_changed_at::text,'') FROM users WHERE username='worker'").Scan(&u.id, &u.stamp); err != nil {
			t.Fatal(err)
		}
	}
	load()
	// An unenrolled staff member with no mandatory policy passes through.
	u.until = time.Now().Add(time.Minute)
	s.sessions["staff"] = u
	for path, status := range map[string]int{"/dashboard": 200, "/mfa-verify": 303} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "sid", Value: "staff"})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != status || (status == 303 && w.Header().Get("Location") != "/") {
			t.Fatalf("staff %s: %d %s", path, w.Code, w.Header().Get("Location"))
		}
	}
	cleared := func() {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, `SELECT NOT mfa_enabled AND mfa_secret IS NULL AND mfa_last_used_step IS NULL
 AND NOT EXISTS(SELECT FROM user_mfa_recovery_codes WHERE id_user=$1) FROM users WHERE id=$1`, u.id).Scan(&ok); err != nil || !ok {
			t.Fatal("MFA state not cleared", err)
		}
	}
	reset := func() {
		t.Helper()
		w := httptest.NewRecorder()
		s.users(w, httptest.NewRequest("POST", "/users/"+u.id+"/mfa-reset", nil), admin, "wizard")
		if w.Code != 303 {
			t.Fatal("admin reset", w.Code)
		}
		cleared()
		load()
	}
	otp := func(secret string, step int64) string {
		v, err := security.TOTP(secret, step)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	settings := func(action string, enabled bool, want int, marker string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/settings/mfa/"+action, nil)
		req.PostForm = url.Values{"code": {"000000"}}
		w := httptest.NewRecorder()
		s.mfa(w, req, u, "worker", enabled, false)
		if w.Code != want {
			t.Fatalf("%s: status %d", action, w.Code)
		}
		if want == 200 && (!strings.Contains(w.Body.String(), marker) || !strings.Contains(w.Body.String(), "mfa-error")) {
			t.Fatalf("%s: missing form or error", action)
		}
		if want == 303 && w.Header().Get("Location") != "/settings/mfa?error" {
			t.Fatalf("%s: missing error redirect", action)
		}
	}
	settings("enable", false, 303, "")
	// Keep the negative fixtures distinct from valid codes even at a step boundary.
	step := time.Now().Unix() / 30
	for attempts := 0; attempts < 10; attempts++ {
		secret, err := s.startEnrollment(false)
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]bool{"000000": true, "999999": true}
		for i := step - 1; i <= step+2; i++ {
			values[otp(secret, i)] = true
		}
		if len(values) == 6 {
			u.pending = secret
			break
		}
	}
	if u.pending == "" {
		t.Fatal("could not generate distinct test codes")
	}
	settings("enable", false, 200, "mfa-secret")
	cleared()
	code := otp(u.pending, step)
	next := otp(u.pending, step+1)
	missing := Server{cfg: Config{Key: " "}, db: db}
	if _, err := missing.factor(ctx, &u, "enable", code, ""); err == nil {
		t.Fatal("completed without encryption key")
	}
	if _, err := s.factor(ctx, &u, "enable", "000000", ""); err != invalidCode {
		t.Fatal("wrong enrollment code", err)
	}
	cleared()
	enroll := func() []string {
		codes, err := s.factor(ctx, &u, "enable", code, "")
		if err != nil || len(codes) != 10 {
			t.Fatal("enroll", err)
		}
		seen := map[string]bool{}
		for _, v := range codes {
			if seen[v] || v == "" {
				t.Fatal("duplicate or empty recovery code")
			}
			seen[v] = true
		}
		return codes
	}
	codes := enroll()
	if _, err := s.startEnrollment(true); err == nil {
		t.Fatal("started second enrollment")
	}
	other := u
	other.pending = security.RandomBase32(20)
	if _, err := s.factor(ctx, &other, "enable", otp(other.pending, step), ""); err != invalidCode {
		t.Fatal("re-enrollment", err)
	}
	var encrypted string
	var savedStep int64
	if err := db.QueryRow(ctx, "SELECT mfa_secret,mfa_last_used_step FROM users WHERE id=$1 AND mfa_enabled", u.id).Scan(&encrypted, &savedStep); err != nil || savedStep != step {
		t.Fatal("stored step", err)
	}
	if plain, err := security.Open(cfg.Key, encrypted); err != nil || plain != u.pending {
		t.Fatal("stored secret", err)
	}
	remaining := func(want int) {
		t.Helper()
		var count int
		var hashed bool
		if err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE used_at IS NULL),bool_and(length(code_hash)=64 AND position($2 in code_hash)=0)
 FROM user_mfa_recovery_codes WHERE id_user=$1`, u.id, codes[0]).Scan(&count, &hashed); err != nil || count != want || !hashed {
			t.Fatal("recovery codes", count, err)
		}
	}
	// Isolate the controller attempts from the three-attempt lock test.
	s.limits.Clear("mfa:" + u.id)
	settings("disable", true, 303, "")
	settings("recovery-codes", true, 200, "mfa-remaining-recovery")
	s.limits.Clear("mfa:" + u.id)
	remaining(10)
	for _, tc := range []struct {
		code, recovery string
		want           error
	}{
		{code, "", replayedCode}, {next, "", nil}, {next, "", replayedCode}, {"999999", "", invalidCode},
		{"", codes[0], nil}, {"", codes[0], invalidCode}, {"", codes[1], nil},
	} {
		if _, err := s.factor(ctx, &u, "verify", tc.code, tc.recovery); err != tc.want {
			t.Fatalf("verification got %v want %v", err, tc.want)
		}
	}
	remaining(8)
	post := func(path, token, recovery string, required bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, nil)
		req.PostForm = url.Values{"code": {token}, "recoveryCode": {recovery}}
		w := httptest.NewRecorder()
		s.mfa(w, req, u, "worker", true, required)
		return w
	}
	if w := post("/settings/mfa/disable", next, "", true); w.Code != 403 {
		t.Fatal("required disable", w.Code)
	}
	verifyError := func(token, recovery, msg string) {
		t.Helper()
		w := post("/mfa-verify", token, recovery, false)
		if w.Code != 200 || !strings.Contains(w.Body.String(), msg) || !strings.Contains(w.Body.String(), "mfa-verify-submit") {
			t.Fatal("missing verification error", w.Code, msg)
		}
	}
	for range 3 {
		verifyError("000000", "", "Kode tidak valid")
	}
	verifyError("000000", "", "Terlalu banyak percobaan")
	verifyError("", "AAAA-BBBB-CCCC-DDDD", "Terlalu banyak percobaan")
	verifyError("", codes[2], "Terlalu banyak percobaan")
	remaining(8)
	reset()
	codes = enroll()
	newer, err := s.factor(ctx, &u, "recovery-codes", next, "")
	if err != nil || len(newer) != 10 {
		t.Fatal("rotation", err)
	}
	for _, v := range newer {
		if slices.Contains(codes, v) {
			t.Fatal("reused recovery code")
		}
	}
	if _, err = s.factor(ctx, &u, "verify", "", codes[0]); err != invalidCode {
		t.Fatal("superseded code", err)
	}
	if _, err = s.factor(ctx, &u, "verify", "", newer[0]); err != nil {
		t.Fatal("new recovery code", err)
	}
	reset()
	enroll()
	if _, err = s.factor(ctx, &u, "disable", next, ""); err != nil {
		t.Fatal("disable", err)
	}
	cleared()
}
