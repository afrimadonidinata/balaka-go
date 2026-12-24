package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const rememberCookie = "__Host-balaka-remember"

type RememberConfig struct {
	Enabled, RequireMFA bool
	Duration            time.Duration
}

func ParseRemember(enabled, duration, require string) (RememberConfig, error) {
	c := RememberConfig{Enabled: true, RequireMFA: true, Duration: 7 * 24 * time.Hour}
	for _, opt := range []struct {
		value string
		dest  *bool
	}{{enabled, &c.Enabled}, {require, &c.RequireMFA}} {
		switch opt.value {
		case "", "true":
		case "false":
			*opt.dest = false
		default:
			return c, errors.New("APP_REMEMBER_ME_ENABLED and APP_REMEMBER_ME_REQUIRE_MFA must be true or false")
		}
	}
	if duration != "" {
		d, err := time.ParseDuration(duration)
		if err != nil || d < time.Second || d > 30*24*time.Hour || d%time.Second != 0 {
			return c, errors.New("APP_REMEMBER_ME_DURATION must be whole seconds between 1s and 720h")
		}
		c.Duration = d
	}
	return c, nil
}

// Go-only metadata, independent of the historical Flyway migrations.
func ensureRemember(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS balaka_remember (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 digest bytea UNIQUE NOT NULL, stamp text NOT NULL, agent text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), used_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL);
 ALTER TABLE balaka_remember ADD COLUMN IF NOT EXISTS mfa_verified boolean NOT NULL DEFAULT false;
 CREATE INDEX IF NOT EXISTS balaka_remember_user ON balaka_remember(user_id);
 CREATE INDEX IF NOT EXISTS balaka_remember_expiry ON balaka_remember(expires_at);
 DELETE FROM balaka_remember WHERE expires_at<=now();`)
	return err
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func setRemember(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: rememberCookie, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}

func (s *Server) forget(w http.ResponseWriter, r *http.Request, u session) error {
	raw := cookie(r, rememberCookie)
	if raw == "" && u.device == "" {
		return nil
	}
	setRemember(w, "", -1)
	if !s.cfg.Remember.Enabled {
		return nil
	}
	_, err := s.db.Exec(r.Context(), `DELETE FROM balaka_remember WHERE digest=$1 OR id=NULLIF($2,'')::uuid`, tokenHash(raw), u.device)
	return err
}

func browserName(r *http.Request) string {
	ua := r.UserAgent()
	platform := ""
	for _, os := range []string{"Android", "iPhone", "iPad", "Windows", "Macintosh", "Linux"} {
		if strings.Contains(ua, os) {
			platform = " · " + os
			break
		}
	}
	for _, b := range []struct{ match, label string }{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(ua, b.match) {
			return b.label + platform
		}
	}
	return "Browser" + platform
}

func (s *Server) issueRemember(w http.ResponseWriter, r *http.Request, u *session) bool {
	if !u.remember || (s.cfg.Remember.RequireMFA && !u.verified) || !s.cfg.Remember.Enabled || u.link != "" || u.device != "" {
		return true
	}
	u.remember = false
	raw := rand.Text()
	age := int(s.cfg.Remember.Duration / time.Second)
	err := s.db.QueryRow(r.Context(), `INSERT INTO balaka_remember(user_id,digest,stamp,agent,expires_at,mfa_verified)
 SELECT id,$2,$3,$4,now()+make_interval(secs=>$5),mfa_enabled FROM users
 WHERE id=$1 AND active AND deleted_at IS NULL AND NOT password_change_required
 AND coalesce(credentials_changed_at::text,'')=$3 AND (mfa_enabled=$6) RETURNING id::text`,
		u.id, tokenHash(raw), u.stamp, browserName(r), age, u.verified).Scan(&u.device)
	if err != nil {
		s.fail(w, 500)
		return false
	}
	setRemember(w, raw, age)
	return true
}

// Only trust MFA completed at issuance. Legacy tokens have no MFA proof.
// Consume once and replace atomically. Rotation never moves the original deadline.
func (s *Server) resume(w http.ResponseWriter, r *http.Request) bool {
	raw := cookie(r, rememberCookie)
	if raw == "" || !s.cfg.Remember.Enabled || r.Method != http.MethodGet || r.URL.Path == "/logout" {
		return false
	}
	next := rand.Text()
	var u session
	var age int
	err := s.db.QueryRow(r.Context(), `UPDATE balaka_remember d SET digest=$2,used_at=now(),
 expires_at=least(d.expires_at,d.created_at+make_interval(secs=>$4))
 FROM users u WHERE digest=$1 AND d.user_id=u.id AND u.active AND u.deleted_at IS NULL
 AND NOT u.password_change_required AND d.mfa_verified=u.mfa_enabled AND (d.mfa_verified OR NOT $3)
 AND coalesce(u.credentials_changed_at::text,'')=d.stamp AND d.expires_at>now()
 AND d.created_at+make_interval(secs=>$4)>now()
 RETURNING d.id::text,u.id::text,d.stamp,d.mfa_verified,ceil(extract(epoch FROM d.expires_at-now()))::int`,
		tokenHash(raw), tokenHash(next), s.cfg.Remember.RequireMFA, s.cfg.Remember.Duration.Seconds()).Scan(&u.device, &u.id, &u.stamp, &u.verified, &age)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		s.fail(w, 503)
		return true
	}
	u.restored = true
	setRemember(w, next, age)
	s.startSession(w, r, u)
	redirect(w, r, "/dashboard")
	return true
}
