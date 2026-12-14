// Package web serves Balaka's first-run wizard and authenticated pages.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed pages.html
var pages string

//go:embed style.css
var style string
var view = template.Must(template.New("pages").Parse(pages))

type session struct {
	id, stamp string
	until     time.Time
}
type Server struct {
	db       *pgxpool.Pool
	cfg      Config
	mu       sync.Mutex
	sessions map[string]session
}

func New(ctx context.Context, db *pgxpool.Pool, cfg Config) (http.Handler, error) {
	if err := cfg.guard(ctx, db); err != nil {
		return nil, err
	}
	s := &Server{db: db, cfg: cfg, sessions: make(map[string]session)}
	return http.NewCrossOriginProtection().Handler(s), nil
}

func redirect(w http.ResponseWriter, r *http.Request, path string) {
	http.Redirect(w, r, path, http.StatusSeeOther)
}
func (s *Server) cookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil, MaxAge: age})
}
func cookie(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}
func (s *Server) fail(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
	_ = view.ExecuteTemplate(w, "error", status)
}

type dashboard struct{ Missing, AR, AP string }

func (s *Server) render(w http.ResponseWriter, r *http.Request, name, msg string, status int) {
	token := cookie(r, "csrf")
	if token == "" {
		token = rand.Text()
		s.cookie(w, r, "csrf", token, 0)
	}
	data := map[string]any{"CSRF": token, "Message": msg, "Packs": industries, "Build": s.cfg, "Page": name}
	if name == "dashboard" {
		var d dashboard
		err := s.db.QueryRow(r.Context(), `SELECT CASE WHEN id_receivable_account IS NULL THEN 'Piutang Usaha' WHEN id_payable_account IS NULL THEN 'Hutang Usaha' ELSE '' END,
 replace(round(coalesce(sum(debit_amount-credit_amount) FILTER(WHERE id_account=id_receivable_account),0)/1000000,1)::text,'.',','),
 replace(round(coalesce(sum(credit_amount-debit_amount) FILTER(WHERE id_account=id_payable_account),0)/1000000,1)::text,'.',',')
 FROM company_config LEFT JOIN journal_entries ON journal_entries.deleted_at IS NULL AND journal_entries.posted_at IS NOT NULL AND journal_entries.voided_at IS NULL
 GROUP BY company_config.id LIMIT 1`).Scan(&d.Missing, &d.AR, &d.AP)
		if err != nil {
			s.fail(w, 500)
			return
		}
		data["KPI"] = d
		var cash string
		if err := s.db.QueryRow(r.Context(), `SELECT coalesce(sum(debit_amount-credit_amount),0)::text FROM journal_entries j
 JOIN chart_of_accounts a ON a.id=j.id_account WHERE a.is_cash_bank AND j.posted_at IS NOT NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL`).Scan(&cash); err != nil {
			s.fail(w, 500)
			return
		}
		data["Cash"] = cash
	}
	if name == "settings" {
		var payable string
		if err := s.db.QueryRow(r.Context(), `SELECT coalesce(a.account_code||' · '||a.account_name,'Belum dikonfigurasi')
 FROM company_config c LEFT JOIN chart_of_accounts a ON c.id_payable_account=a.id LIMIT 1`).Scan(&payable); err != nil {
			s.fail(w, 500)
			return
		}
		data["Payable"] = payable
	}
	w.WriteHeader(status)
	_ = view.ExecuteTemplate(w, "page", data)
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	path := r.URL.Path
	if path == "/style.css" && r.Method == "GET" {
		h.Set("Content-Type", "text/css")
		_, _ = w.Write([]byte(style))
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		s.fail(w, 405)
		return
	}
	if path == "/setup" && !s.cfg.Setup {
		s.fail(w, 404)
		return
	}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		csrf := cookie(r, "csrf")
		if r.ParseForm() != nil || csrf == "" || subtle.ConstantTimeCompare([]byte(csrf), []byte(r.PostForm.Get("_csrf"))) != 1 {
			s.fail(w, 403)
			return
		}
	}
	if path == "/setup" {
		s.setup(w, r)
		return
	}
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/error") {
		s.fail(w, 404)
		return
	}
	if s.cfg.Setup {
		var empty bool
		if err := s.db.QueryRow(r.Context(), "SELECT NOT EXISTS(SELECT FROM users)").Scan(&empty); err != nil {
			s.fail(w, 500)
			return
		}
		if empty {
			redirect(w, r, "/setup")
			return
		}
	}
	if path == "/login" {
		if r.Method == "POST" {
			s.login(w, r)
		} else {
			s.render(w, r, "login", "", 200)
		}
		return
	}
	sid := cookie(r, "sid")
	s.mu.Lock()
	user, ok := s.sessions[sid]
	if path == "/logout" && r.Method == "POST" {
		delete(s.sessions, sid)
		ok = false
	}
	s.mu.Unlock()
	if !ok || time.Now().After(user.until) {
		s.cookie(w, r, "sid", "", -1)
		redirect(w, r, "/login")
		return
	}
	var admin bool
	err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT FROM user_roles WHERE id_user=users.id AND role='ADMIN')
 FROM users WHERE id=$1 AND active AND deleted_at IS NULL AND NOT mfa_enabled AND NOT password_change_required AND coalesce(credentials_changed_at::text,'')=$2`, user.id, user.stamp).Scan(&admin)
	if err != nil {
		redirect(w, r, "/login")
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	switch path {
	case "/":
		redirect(w, r, "/dashboard")
	case "/dashboard", "/about":
		s.render(w, r, path[1:], "", 200)
	case "/settings", "/users":
		if !admin {
			s.fail(w, 403)
			return
		}
		s.render(w, r, path[1:], "", 200)
	default:
		s.fail(w, 404)
	}
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var u session
	var hash string
	err := s.db.QueryRow(r.Context(), `SELECT id::text,password,coalesce(credentials_changed_at::text,'') FROM users
 WHERE username=$1 AND active AND deleted_at IS NULL AND NOT mfa_enabled AND NOT password_change_required`, r.PostForm.Get("username")).Scan(&u.id, &hash, &u.stamp)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(r.PostForm.Get("password"))) != nil {
		s.render(w, r, "login", "Username atau password salah", 401)
		return
	}
	id := rand.Text()
	u.until = time.Now().Add(30 * time.Minute)
	s.mu.Lock()
	for key, old := range s.sessions {
		if time.Now().After(old.until) {
			delete(s.sessions, key)
		}
	}
	delete(s.sessions, cookie(r, "sid"))
	s.sessions[id] = u
	s.mu.Unlock()
	s.cookie(w, r, "sid", id, 1800)
	s.cookie(w, r, "csrf", rand.Text(), 0)
	redirect(w, r, "/dashboard")
}
