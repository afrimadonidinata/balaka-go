package web

import (
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os/exec"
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

func optionalFactor(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	s := &Server{cfg: cfg, db: db}
	var u session
	if err := db.QueryRow(ctx, "SELECT id::text,coalesce(credentials_changed_at::text,'') FROM users WHERE username='worker'").Scan(&u.id, &u.stamp); err != nil {
		t.Fatal(err)
	}
	u.pending = security.RandomBase32(20)
	step := time.Now().Unix() / 30
	code, _ := security.TOTP(u.pending, step)
	codes, err := s.factor(ctx, &u, "enable", code, "")
	if err != nil || len(codes) != 10 {
		t.Fatal("enrollment", err)
	}
	if _, err := s.factor(ctx, &u, "enable", code, ""); err == nil {
		t.Fatal("re-enrollment")
	}
	fresh := func() string {
		if _, err := db.Exec(ctx, "UPDATE users SET mfa_last_used_step=NULL WHERE id=$1", u.id); err != nil {
			t.Fatal(err)
		}
		code, _ := security.TOTP(u.pending, time.Now().Unix()/30)
		return code
	}
	newer, err := s.factor(ctx, &u, "recovery-codes", fresh(), "")
	if err != nil || len(newer) != 10 {
		t.Fatal(err)
	}
	if _, err = s.factor(ctx, &u, "verify", "", codes[0]); err == nil {
		t.Fatal("superseded code")
	}
	if _, err = s.factor(ctx, &u, "disable", fresh(), ""); err != nil {
		t.Fatal(err)
	}
	var cleared bool
	if err = db.QueryRow(ctx, `SELECT NOT mfa_enabled AND mfa_secret IS NULL AND mfa_last_used_step IS NULL
 AND NOT EXISTS(SELECT FROM user_mfa_recovery_codes WHERE id_user=$1) FROM users WHERE id=$1`, u.id).Scan(&cleared); err != nil || !cleared {
		t.Fatal("MFA not cleared", err)
	}
}
