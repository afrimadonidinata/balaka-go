package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/blob"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/mail"
	"strings"
)

//go:embed packs/*.copy
var packs embed.FS
var industries = []string{"it-service", "coffee-shop", "online-seller", "campus"}

type Config struct {
	Remember                  RememberConfig
	Turnstile                 TurnstileConfig
	Store                     *blob.Store
	OIDC                      OIDCConfig
	MFAMaxAttempts            int
	TelegramSecret            string
	UploadDir                 string
	RequiredRoles             []string
	SendReset                 resetSender
	Profile, Key, Commit, Tag string
	Setup, AutoSetup          bool
}

func (c Config) development() bool {
	switch c.Profile {
	case "dev", "test", "functional":
		return true
	}
	return false
}

func (c Config) guard(ctx context.Context, db *pgxpool.Pool) error {
	if c.development() {
		return nil
	}
	if err := security.ValidateEncryptionKey(c.Key); err != nil {
		return err
	}
	var seeded, empty bool
	var hash string
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users WHERE id='a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'),
 NOT EXISTS(SELECT FROM users),coalesce((SELECT password FROM users WHERE username='admin'),'')`).Scan(&seeded, &empty, &hash)
	if err != nil {
		return err
	}
	if seeded || bcrypt.CompareHashAndPassword([]byte(hash), []byte("admin")) == nil {
		return errors.New("replace seeded or default administrator before serving")
	}
	if empty && !c.Setup {
		return errors.New("no users and setup disabled")
	}
	return nil
}

// Only embedded reference COPY blocks are accepted. Never execute submitted SQL.
func seed(ctx context.Context, tx pgx.Tx, industry string) error {
	data, err := packs.ReadFile("packs/" + industry + ".copy")
	if err != nil {
		return err
	}
	for len(data) > 0 {
		header, rest, ok := bytes.Cut(data, []byte("\n"))
		body, next, end := bytes.Cut(rest, []byte("\n\\.\n"))
		if !ok || !end || !bytes.HasPrefix(header, []byte("COPY public.")) || !bytes.HasSuffix(header, []byte(" FROM stdin;")) {
			return errors.New("invalid seed format")
		}
		if _, err := tx.Conn().PgConn().CopyFrom(ctx, bytes.NewReader(body), string(header)); err != nil {
			return fmt.Errorf("seed %s: %w", industry, err)
		}
		data = next
	}
	return nil
}

// Keep Go installation metadata separate from the shared Java Flyway history.
// A completed installation stays closed even if its user rows are later lost.
func (c *Config) prepareSetup(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('balaka.setup'));
 CREATE TABLE IF NOT EXISTS public.balaka_setup (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 completed_at timestamptz NOT NULL DEFAULT now());
 INSERT INTO public.balaka_setup(singleton)
 SELECT true WHERE EXISTS(SELECT FROM users) OR EXISTS(SELECT FROM company_config)
 OR EXISTS(SELECT FROM transactions)
 ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		var closed, empty bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM public.balaka_setup),NOT EXISTS(SELECT FROM users)`).Scan(&closed, &empty); err != nil {
			return err
		}
		if c.AutoSetup {
			c.Setup = !closed
		}
		if closed && empty {
			return errors.New("setup already completed but no users remain; verify database or restore backup")
		}
		return nil
	})
}

const pendingSetupSQL = `SELECT NOT EXISTS(SELECT FROM public.balaka_setup) AND NOT EXISTS(SELECT FROM users)`

func (s *Server) setupPending(ctx context.Context) (bool, error) {
	var pending bool
	err := s.db.QueryRow(ctx, pendingSetupSQL).Scan(&pending)
	if err == nil && !pending && s.cfg.AutoSetup {
		s.setupClosed.Store(true)
	}
	return pending, err
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pending, err := s.setupPending(ctx)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if !pending {
		if s.cfg.AutoSetup {
			s.fail(w, 404)
		} else {
			redirect(w, r, "/login")
		}
		return
	}
	if r.Method == "GET" {
		s.render(w, r, "setup", "", 200)
		return
	}
	form := r.PostForm
	username, full, email := strings.TrimSpace(form.Get("username")), strings.TrimSpace(form.Get("fullName")), strings.TrimSpace(form.Get("email"))
	pass, pack := form.Get("password"), form.Get("industryPack")
	addr, err := mail.ParseAddress(email)
	if len([]rune(username)) < 3 || len(username) > 100 || full == "" || len(full) > 255 || len(email) > 255 || email != "" && (err != nil || addr.Address != email) || len([]rune(pass)) < 8 || len(pass) > 72 || !validPack(pack) {
		s.render(w, r, "setup", "Data tidak valid", 400)
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		s.fail(w, 500)
		return
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, pendingSetupSQL).Scan(&pending); err != nil || !pending {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO public.balaka_setup DEFAULT VALUES"); err != nil {
			return err
		}
		if err := seed(ctx, tx, pack); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `WITH admin AS (INSERT INTO users (id,username,password,full_name,email)
 VALUES(gen_random_uuid(),$1,$2,$3,NULLIF($4,'')) RETURNING id)
 INSERT INTO user_roles(id,id_user,role,created_by) SELECT gen_random_uuid(),id,'ADMIN','setup-wizard' FROM admin`, username, string(hash), full, email)
		return err
	})
	if err != nil {
		s.fail(w, 500)
		return
	}
	if s.cfg.AutoSetup {
		s.setupClosed.Store(true)
	}
	redirect(w, r, "/login")
}

func validPack(name string) bool {
	for _, pack := range industries {
		if pack == name {
			return true
		}
	}
	return false
}
