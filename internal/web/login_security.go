package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Go-only settings live outside the reference Flyway history, like balaka_remember.
// Serialize first startup so concurrent instances cannot import different keys.
func ensureLoginSecurity(ctx context.Context, db *pgxpool.Pool, cfg Config) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('balaka_login_security'))"); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT to_regclass('public.balaka_login_security') IS NOT NULL").Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		initial := cfg.Turnstile
		if err := initial.configure(cfg.OIDC.Origin); err != nil {
			return err
		}
		encrypted := ""
		if initial.SecretKey != "" {
			var err error
			encrypted, err = security.Seal(cfg.Key, initial.SecretKey)
			if err != nil {
				return errors.New("cannot encrypt initial Turnstile secret")
			}
		}
		_, err := tx.Exec(ctx, `CREATE TABLE public.balaka_login_security (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 enabled boolean NOT NULL, site_key text NOT NULL, secret_enc text NOT NULL,
 revision bigint NOT NULL DEFAULT 0,
 CHECK(secret_enc='' OR secret_enc LIKE 'ENC:%'),
 CHECK(NOT enabled OR (site_key<>'' AND secret_enc<>'')))`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO public.balaka_login_security(enabled,site_key,secret_enc) VALUES($1,$2,$3)", encrypted != "", initial.SiteKey, encrypted)
		return err
	})
}

type loginSettings struct {
	enabled         bool
	site, encrypted string
	revision        int64
}

func (s *Server) loginSettings(ctx context.Context) (loginSettings, error) {
	var v loginSettings
	err := s.db.QueryRow(ctx, "SELECT enabled,site_key,secret_enc,revision FROM public.balaka_login_security WHERE singleton").Scan(&v.enabled, &v.site, &v.encrypted, &v.revision)
	return v, err
}

// Read once per sign-in attempt so rendering, method checks and verification agree.
func (s *Server) loginProtection(r *http.Request) (TurnstileConfig, error) {
	v, err := s.loginSettings(r.Context())
	if err != nil || !v.enabled {
		return TurnstileConfig{}, err
	}
	return s.checkProtection(v.site, v.encrypted)
}

func (s *Server) checkProtection(site, encrypted string) (TurnstileConfig, error) {
	var err error
	c := TurnstileConfig{SiteKey: site, transport: s.cfg.Turnstile.transport}
	c.SecretKey, err = security.Open(s.cfg.Key, encrypted)
	if err != nil || strings.TrimSpace(c.SecretKey) == "" || c.configure(s.cfg.OIDC.Origin) != nil {
		return TurnstileConfig{}, errors.New("invalid login protection settings")
	}
	return c, nil
}

func (s *Server) loginSecurity(w http.ResponseWriter, r *http.Request, username string, roles []string) {
	if !slices.Contains(roles, "ADMIN") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	v, err := s.loginSettings(ctx)
	if err != nil {
		s.fail(w, 503)
		return
	}
	show := func(status int, problem string) {
		data := obj{"Enabled": v.enabled, "SiteKey": v.site, "HasSecret": v.encrypted != "", "Revision": v.revision}
		s.billingFlash(r, "settings/security/", data)
		if problem != "" {
			data["Problem"] = problem
		}
		s.accountPage(w, r, "login-security", data, status)
	}
	if r.Method == "GET" {
		show(200, "")
		return
	}
	revision, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
	if err != nil || revision != v.revision {
		show(409, "Pengaturan sudah berubah. Periksa kembali sebelum menyimpan.")
		return
	}
	site := strings.TrimSpace(r.PostForm.Get("siteKey"))
	secret := strings.TrimSpace(r.PostForm.Get("secretKey"))
	enabled := r.PostForm.Has("enabled")
	if len(site) > 255 || len(secret) > 1024 || strings.ContainsAny(site+secret, " \r\n\t") || site != "" && site == secret {
		show(400, "Periksa kembali format kunci Turnstile.")
		return
	}
	if site != v.site && v.encrypted != "" && secret == "" {
		show(400, "Masukkan secret baru saat mengganti site key.")
		return
	}
	encrypted := v.encrypted
	if secret != "" {
		encrypted, err = security.Seal(s.cfg.Key, secret)
		if err != nil {
			show(503, "Kunci enkripsi aplikasi tidak tersedia.")
			return
		}
	}
	if (site == "") != (encrypted == "") || enabled && site == "" {
		show(400, "Lengkapi site key dan secret sebelum mengaktifkan Turnstile.")
		return
	}
	if enabled {
		if _, err := s.checkProtection(site, encrypted); err != nil {
			show(400, "Periksa kunci enkripsi dan alamat aplikasi.")
			return
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE public.balaka_login_security SET enabled=$1,site_key=$2,secret_enc=$3,revision=revision+1 WHERE singleton AND revision=$4`, enabled, site, encrypted, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(ctx, `INSERT INTO security_audit_logs(event_type,username,details) VALUES('TURNSTILE_SETTINGS',$1,$2)`, username, "enabled="+strconv.FormatBool(enabled)+", secret_changed="+strconv.FormatBool(secret != ""))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, 409)
		return
	}
	if err != nil {
		s.fail(w, 500)
		return
	}
	s.billingRedirect(w, r, "settings/security", "", "", "Pengaturan keamanan berhasil disimpan.")
}
