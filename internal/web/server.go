// Package web serves Balaka's first-run wizard and authenticated pages.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/blob"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed pages.html
var pages string

//go:embed accounts.html
var accounts string

//go:embed report-tools.js
var reportToolsJS []byte

//go:embed finance.js
var financeJS []byte

//go:embed calculator.js
var calculatorJS []byte

//go:embed users.js
var usersJS []byte

//go:embed company.js
var companyJS []byte

//go:embed quick.js
var quickJS []byte

//go:embed transactions.js
var transactionJS []byte

//go:embed tags.js
var tagsJS []byte

//go:embed recovery.js
var recoveryJS string

//go:embed regional.js
var regionalJS string

//go:embed layout.js
var layoutJS string

//go:embed style.css
var style string

//go:embed mfa.html
var mfaPages string

var view = template.Must(template.New("pages").Parse(pages + accounts + mfaPages))

func init() { template.Must(view.ParseFS(bookPages, "books/*.html")) }

type session struct {
	remember, restored                       bool
	device, publicID, agent                  string
	started                                  time.Time
	tagPath, tagMessage                      string
	link                                     string
	invoiceNum, invoiceError, invoiceMessage string
	pending                                  string
	verified                                 bool
	id, stamp                                string
	until                                    time.Time
}
type Server struct {
	setupClosed atomic.Bool
	flows       map[string]loginFlow
	limits      security.Limits
	attempts    security.LoginAttempts
	db          *pgxpool.Pool
	cfg         Config
	mu          sync.Mutex
	sessions    map[string]session
}

func New(ctx context.Context, db *pgxpool.Pool, cfg Config) (http.Handler, error) {
	if cfg.Store == nil {
		cfg.Store = blob.Local(cfg.UploadDir)
	}
	if cfg.RequiredRoles == nil {
		cfg.RequiredRoles = []string{"ADMIN", "OWNER"}
	}
	for _, role := range cfg.RequiredRoles {
		if !security.KnownRole(role) {
			return nil, fmt.Errorf("invalid MFA role %q", role)
		}
	}
	if cfg.Setup || cfg.AutoSetup {
		if err := cfg.prepareSetup(ctx, db); err != nil {
			return nil, err
		}
	}
	if err := cfg.guard(ctx, db); err != nil {
		return nil, err
	}
	if err := cfg.OIDC.validate(); err != nil {
		return nil, err
	}
	if cfg.OIDC.active() {
		if cfg.Setup {
			return nil, fmt.Errorf("disable setup before enabling SSO")
		}
		if err := ensureIdentities(ctx, db); err != nil {
			return nil, err
		}
		if cfg.OIDC.Mode == "sso" {
			cfg.SendReset = nil
			var ready bool
			if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM oidc_links l JOIN users u ON l.user_id=u.id JOIN user_roles r ON r.id_user=u.id WHERE l.issuer=$1 AND u.active AND u.deleted_at IS NULL AND r.role='ADMIN')`, cfg.OIDC.Issuer).Scan(&ready); err != nil || !ready {
				return nil, fmt.Errorf("link an active administrator in hybrid mode first")
			}
		}
	}
	if cfg.OIDC.Mode == "sso" {
		cfg.Remember.Enabled = false
	}
	if cfg.Remember.Enabled {
		if cfg.Remember.Duration < time.Second || cfg.Remember.Duration > 720*time.Hour {
			return nil, fmt.Errorf("invalid remember duration")
		}
		if err := ensureRemember(ctx, db); err != nil {
			return nil, err
		}
	}
	if _, err := db.Exec(ctx, agingSchema+";"+settlementSchema+";"+creditSchema+";"+regionalSchema+";"+payrollHistorySchema); err != nil {
		return nil, err
	}
	if err := ensureLoginSecurity(ctx, db, cfg); err != nil {
		return nil, err
	}
	cfg.Turnstile.SiteKey, cfg.Turnstile.SecretKey = "", ""
	s := &Server{flows: make(map[string]loginFlow), db: db, cfg: cfg, sessions: make(map[string]session)}
	return http.NewCrossOriginProtection().Handler(s), nil
}

func redirect(w http.ResponseWriter, r *http.Request, path string) {
	http.Redirect(w, r, path, http.StatusSeeOther)
}
func (s *Server) cookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: true, MaxAge: age}
	// Preserve HTTP for local setup. A proxy terminates TLS for OIDC deployments.
	if r.TLS == nil && !s.cfg.OIDC.active() && !strings.HasPrefix(s.cfg.OIDC.Origin, "https://") {
		c.Secure = false
	}
	http.SetCookie(w, c)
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
	s.accountPage(w, r, name, map[string]any{"Message": msg}, status)
}
func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, name string, data map[string]any, status int) {
	token := r.PathValue("rotatedCSRF")
	if token == "" {
		token = cookie(r, "csrf")
	}
	if token == "" {
		token = rand.Text()
		s.cookie(w, r, "csrf", token, 0)
	}
	data["CSRF"] = token
	data["Packs"] = industries
	data["Build"] = struct{ Commit, Tag string }{s.cfg.Commit, s.cfg.Tag}
	data["Page"] = name
	data["Numbers"] = numbers(r.Context())
	data["Reauth"] = name == "login" && r.URL.Query().Has("reauth")
	if name == "login" && s.cfg.Remember.Enabled {
		data["Remember"] = true
		data["RememberMFA"] = s.cfg.Remember.RequireMFA
	}
	if name == "login" && r.PathValue("turnstileSite") != "" {
		data["Turnstile"] = r.PathValue("turnstileSite")
		const cloudflare = "https://challenges.cloudflare.com"
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src "+cloudflare+"; frame-src "+cloudflare+"; connect-src "+cloudflare)
	}
	if s.cfg.OIDC.active() {
		data["Provider"] = s.cfg.OIDC.Name
		data["SSOOnly"] = s.cfg.OIDC.Mode == "sso"
	}
	if data["TransactionUI"] == true || name == "tags" || data["QuickEntry"] == true {
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'; connect-src 'self'")
	}
	if name == "mfa" && r.URL.Query().Has("error") {
		data["Error"] = "Kode tidak valid"
	}
	if v, ok := r.Context().Value(layoutKey{}).(viewer); ok && data["Codes"] == nil {
		data["Layout"] = v.navigation(r.URL.Path, s.cfg.OIDC.active())
	}
	if data["Layout"] != nil || name == "password" || (name == "mfa" && data["Codes"] != nil) {
		policy := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "script-src") {
			w.Header().Set("Content-Security-Policy", policy+"; script-src 'self'")
		}
	}
	data["ResetEnabled"] = s.cfg.SendReset != nil
	data["ResetDone"] = r.URL.Query().Has("reset")
	if name == "dashboard" {
		var d dashboard
		err := s.db.QueryRow(r.Context(), `SELECT CASE WHEN id_receivable_account IS NULL THEN 'Piutang Usaha' WHEN id_payable_account IS NULL THEN 'Hutang Usaha' ELSE '' END,
 coalesce(sum(debit_amount-credit_amount) FILTER(WHERE id_account=id_receivable_account),0)::text,
 coalesce(sum(credit_amount-debit_amount) FILTER(WHERE id_account=id_payable_account),0)::text
 FROM company_config LEFT JOIN journal_entries ON EXISTS(SELECT FROM transactions t WHERE t.id=id_transaction AND t.status='POSTED' AND t.deleted_at IS NULL AND t.transaction_date<date_trunc('month',current_date)+interval '1 month') AND journal_entries.deleted_at IS NULL AND journal_entries.posted_at IS NOT NULL AND journal_entries.voided_at IS NULL
 GROUP BY company_config.id LIMIT 1`).Scan(&d.Missing, &d.AR, &d.AP)
		if err != nil {
			s.fail(w, 500)
			return
		}
		data["KPI"] = d
		var cash string
		var accounts []obj
		if err := s.db.QueryRow(r.Context(), dashboardCash).Scan(&cash, &accounts); err != nil {
			s.fail(w, 500)
			return
		}
		data["Cash"], data["CashAccounts"] = cash, accounts
		if err := s.dashboardAlerts(r, data, cash); err != nil {
			s.fail(w, 500)
			return
		}
	}
	if name == "settings" {
		if err := s.companyForm(r, data); err != nil {
			s.fail(w, 500)
			return
		}
		data["Uploads"] = s.cfg.Store != nil
		const policy = "Content-Security-Policy"
		w.Header().Set(policy, strings.Replace(w.Header().Get(policy), "img-src data:", "img-src 'self'", 1)+"; connect-src 'self'")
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
func (s *Server) sessionIdentity(r *http.Request, user session) (username string, roles []string, forced, enabled bool, err error) {
	if user.device != "" {
		var valid bool
		err = s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM balaka_remember WHERE id=$1 AND user_id=$2 AND expires_at>now())`, user.device, user.id).Scan(&valid)
		if err != nil || !valid {
			err = fmt.Errorf("device revoked")
			return
		}
	}
	if user.link != "" {
		var ok bool
		if e := s.db.QueryRow(r.Context(), "SELECT EXISTS(SELECT FROM oidc_links WHERE id=$1 AND user_id=$2 AND issuer=$3)", user.link, user.id, s.cfg.OIDC.Issuer).Scan(&ok); e != nil || !ok {
			err = fmt.Errorf("identity revoked")
			return
		}
	}
	err = s.db.QueryRow(r.Context(), `SELECT ARRAY(SELECT role FROM user_roles WHERE id_user=users.id), password_change_required,username,mfa_enabled
 FROM users WHERE id=$1 AND active AND deleted_at IS NULL AND coalesce(credentials_changed_at::text,'')=$2`, user.id, user.stamp).Scan(&roles, &forced, &username, &enabled)
	return
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	if r.TLS != nil {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	path := r.URL.Path
	if path == "/api/telegram/webhook" {
		s.telegram(w, r)
		return
	}
	resource, _, _ := endpointKey(r)
	formRoute := endpoints[resource].permission != ""
	if _, registered := routes[path]; resourceRules[resource].scope != "" || registered || path == "/api/bills" || billID.MatchString(path) || analysisID.MatchString(path) || ledgerID.MatchString(path) || draftChange(path, r.Method) || uuidPath.MatchString(path) || isAccountAPI(path) || isJournalAPI(path) {
		s.api(w, r)
		return
	}

	if path == "/report-tools.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(reportToolsJS)
		return
	}
	if path == "/finance.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(financeJS)
		return
	}
	if path == "/calculator.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(calculatorJS)
		return
	}
	if path == "/users.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(usersJS)
		return
	}
	if path == "/company.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(companyJS)
		return
	}
	if path == "/chart.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(chartJS)
		return
	}
	if path == "/drafts.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(draftJS)
		return
	}
	if path == "/tags.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(tagsJS)
		return
	}
	if path == "/quick.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(quickJS)
		return
	}
	if path == "/transactions.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(transactionJS)
		return
	}
	if path == "/templates.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(templateJS)
		return
	}
	if path == "/projects.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte(projectJS))
		return
	}
	if path == "/clients.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte(clientJS))
		return
	}
	if path == "/bill.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte(billJS))
		return
	}
	if path == "/service-invoice.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte(serviceInvoiceJS))
		return
	}
	if path == "/invoice-picker.js" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte(invoicePicker))
		return
	}
	if path == "/recovery.js" && r.Method == "GET" {
		h.Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte(recoveryJS))
		return
	}
	if path == "/layout.js" && r.Method == "GET" {
		h.Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte(regionalJS + "\n" + layoutJS))
		return
	}
	if (path == "/style.css" || path == "/css/app.css") && r.Method == "GET" {
		h.Set("Content-Type", "text/css")
		_, _ = w.Write([]byte(style))
		return
	}
	webAction, webID := webJSONAction(r)
	templateAPI := path == "/templates/api" || strings.HasPrefix(path, "/templates/api/")
	if r.Method != "GET" && r.Method != "POST" && !formRoute && webAction == "" && !(templateAPI && (r.Method == "PUT" || r.Method == "DELETE")) {
		s.fail(w, 405)
		return
	}
	if path == "/setup" && (!s.cfg.Setup || s.setupClosed.Load()) {
		s.fail(w, 404)
		return
	}
	if r.Method != "GET" {
		if path == logoPath || path == "/evidence/file" || formRoute && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			r.Body = http.MaxBytesReader(w, r.Body, security.MaxLogo+16384)
			if r.ParseMultipartForm(security.MaxLogo+16384) != nil {
				s.fail(w, 400)
				return
			}
		} else {
			limit := int64(16384)
			if path == "/exchange/import" {
				limit = 2 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		csrf := cookie(r, "csrf")
		err := r.ParseForm()
		token := r.PostForm.Get("_csrf")
		if token == "" && (strings.HasPrefix(path, "/tags/types/") || formRoute || webAction != "" || templateAPI || path == logoPath || strings.HasPrefix(path, "/invoices/") || strings.HasPrefix(path, "/projects/") || path == "/bpjs-calculator/calculate" || path == "/pph21-calculator/calculate") {
			token = r.Header.Get("X-CSRF-TOKEN")
		}
		if err != nil || csrf == "" || subtle.ConstantTimeCompare([]byte(csrf), []byte(token)) != 1 {
			s.fail(w, 403)
			return
		}
	}
	if path == "/setup" {
		s.setup(w, r)
		return
	}
	api := strings.HasPrefix(path, "/api/")
	bucket, max := "general:", 300
	if api {
		bucket, max = "api:", 100
	}
	if !s.limits.Allow(bucket+clientIP(r), max, time.Minute, time.Now()) {
		s.fail(w, 429)
		return
	}
	if strings.HasPrefix(path, "/error") || api && cookie(r, "sid") == "" {
		s.fail(w, 404)
		return
	}
	if s.cfg.Setup && !s.setupClosed.Load() {
		pending, err := s.setupPending(r.Context())
		if err != nil {
			s.fail(w, 500)
			return
		}
		if pending {
			redirect(w, r, "/setup")
			return
		}
	}
	var protection TurnstileConfig
	if path == "/login" || path == "/auth/oidc/login" {
		var err error
		protection, err = s.loginProtection(r)
		if err != nil {
			s.fail(w, 503)
			return
		}
		r.SetPathValue("turnstileSite", protection.SiteKey)
	}
	if path == "/auth/oidc/login" || path == "/auth/oidc/callback" {
		s.oidcLogin(w, r, protection)
		return
	}
	if s.cfg.OIDC.Mode == "sso" && (path == "/forgot-password" || path == "/reset-password" || path == "/login" && r.Method == "POST") {
		s.fail(w, 403)
		return
	}
	if path == "/forgot-password" || path == "/reset-password" {
		s.reset(w, r)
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
	live := ok && time.Now().Before(user.until)
	if path == "/login" {
		if r.Method == "POST" {
			s.login(w, r, protection)
			return
		}
		if !live && r.URL.RawQuery == "" && s.resume(w, r) {
			return
		}
		s.render(w, r, "login", "", 200)
		return
	}
	if path == "/logout" && r.Method == "POST" {
		if err := s.forget(w, r, user); err != nil {
			s.fail(w, 503)
			return
		}
	}
	if !live {
		if !api && (path == "/" || path == "/dashboard" || path == "/self-service/payslips") && s.resume(w, r) {
			return
		}
		s.cookie(w, r, "sid", "", -1)
		if path == "/mfa-verify" {
			s.fail(w, http.StatusUnauthorized)
		} else if path == "/logout" {
			redirect(w, r, "/login?logout")
		} else {
			redirect(w, r, "/login")
		}
		return
	}
	username, roles, forced, enabled, err := s.sessionIdentity(r, user)
	if err != nil {
		s.cookie(w, r, "sid", "", -1)
		redirect(w, r, "/login?expired")
		return
	}
	required := s.required(roles)
	// Session validity and the credential stamp have already been checked.
	// Only the exact logo read is available during the second factor.
	if path == logoPath && r.Method == http.MethodGet {
		s.logo(w, r, roles)
		return
	}
	if path == "/logout" {
		s.accountPage(w, r, "logout", map[string]any{}, 200)
		return
	}
	if path == "/mfa-verify" || (path == "/settings/mfa" && r.Method == http.MethodGet && enabled && !user.verified) {
		s.mfa(w, r, user, username, enabled, required)
		return
	}
	if enabled && !user.verified {
		s.pendingMFA(w, r, "verify", "/mfa-verify")
		return
	}
	if !forced && (!required || enabled) {
		if !strings.HasPrefix(path, "/api/") {
			var raw []byte
			if err := s.db.QueryRow(r.Context(), "SELECT (SELECT settings FROM balaka_regional LIMIT 1)").Scan(&raw); err != nil {
				s.fail(w, 500)
				return
			}
			var n numberFormat
			if len(raw) > 0 && json.Unmarshal(raw, &n) == nil && n.valid() {
				r = r.WithContext(context.WithValue(r.Context(), regionalKey{}, n))
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), layoutKey{}, viewer{username, roles}))
	}
	if user.restored && sensitivePath(path) {
		redirect(w, r, "/login?reauth")
		return
	}
	if path == "/account/password" && (forced || enabled || !required) {
		s.password(w, r, user, forced)
		return
	}
	if forced {
		if api {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"error":"password_change_required","message":"Change the password in the web application first"}`))
			return
		}
		if r.Header.Get("HX-Request") != "" {
			w.Header().Set("X-Password-Change-Required", "true")
			s.fail(w, 403)
			return
		}
		redirect(w, r, "/account/password")
		return
	}
	if path == "/settings/mfa" || strings.HasPrefix(path, "/settings/mfa/") {
		s.mfa(w, r, user, username, enabled, required)
		return
	}
	if required && !enabled {
		s.pendingMFA(w, r, "enroll", "/settings/mfa?required=true")
		return
	}
	switch path {
	case "/settings/regional":
		s.regional(w, r, roles, username)
		return
	case "/settings/security":
		s.loginSecurity(w, r, username, roles)
		return
	case "/settings/sessions":
		s.sessionPage(w, r, user)
		return
	case "/settings/identities":
		s.links(w, r, user, roles)
		return
	case "/bpjs-calculator", "/pph21-calculator", "/bpjs-calculator/calculate", "/pph21-calculator/calculate":
		if !security.Can(roles, "CALCULATOR_USE") {
			s.fail(w, 403)
			return
		}
		s.calculator(w, r)
		return
	}
	if path == "/exchange/customers.json" || path == "/evidence/file" {
		s.exchangeFiles(w, r, username, roles)
		return
	}
	if path == "/journals" || strings.HasPrefix(path, "/journals/") || path == "/transactions/journal-entry/new" {
		s.journals(w, r, roles)
		return
	}
	if strings.HasPrefix(path, "/tags/") {
		s.tags(w, r, roles)
		return
	}
	if path == "/tax/spt" {
		s.spt(w, r, roles)
		return
	}
	if strings.HasPrefix(path, "/settlements/") {
		s.settlement(w, r, username, roles)
		return
	}
	if strings.HasPrefix(path, "/statements/") {
		s.partyReport(w, r, roles)
		return
	}
	if strings.HasPrefix(path, "/reports/aging/") || strings.HasPrefix(path, "/reports/api/aging/") {
		s.aging(w, r, roles)
		return
	}
	if path == "/reports/self-test" || path == "/reports/self-test/explanation" {
		s.selfTest(w, r, username, roles)
		return
	}
	if path == "/invoices/print" {
		s.printInvoice(w, r, roles)
		return
	}
	if s.transactionPage(w, r, username, roles) {
		return
	}
	if s.draftPage(w, r, username, roles) {
		return
	}
	if s.compatibleForm(w, r, username, roles) {
		return
	}
	if formRoute {
		s.serveEndpoint(w, r, username, roles, resource)
		return
	}
	if webAction != "" {
		s.webJSON(w, r, username, roles, webAction, webID)
		return
	}
	if path == "/templates" || strings.HasPrefix(path, "/templates/") || (path == "/transactions/new" && r.URL.Query().Has("templateId")) {
		s.templates(w, r, username, roles, templateAPI)
		return
	}
	if s.operations(w, r, username, roles) {
		return
	}
	if s.books(w, r, username, roles) {
		return
	}
	if path == subjects || strings.HasPrefix(path, subjects+"/") {
		s.privacy(w, r, username, roles)
		return
	}
	if (path == logoPath || path == logoPath+"/delete") && r.Method == "POST" {
		s.logo(w, r, roles)
		return
	}
	if path == "/v3/api-docs" && r.Method == "GET" {
		docs(w)
		return
	}
	if path == "/device" || strings.HasPrefix(path, "/device/") || path == "/settings/devices" || strings.HasPrefix(path, "/settings/api-clients") {
		s.devices(w, r, user.id, username, roles)
		return
	}
	if path == "/users" || strings.HasPrefix(path, "/users/") {
		if !security.Can(roles, "USER_VIEW") {
			s.fail(w, 403)
			return
		}
		s.users(w, r, user.id, username)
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
		if path == "/dashboard" && !security.Can(roles, "DASHBOARD_VIEW") {
			if security.Can(roles, "OWN_PAYSLIP_VIEW") {
				redirect(w, r, "/self-service/payslips")
			} else {
				s.fail(w, 403)
			}
			return
		}
		s.accountPage(w, r, path[1:], obj{"QuickEntry": path == "/dashboard" && security.Can(roles, "TRANSACTION_CREATE")}, 200)
	case "/self-service/payslips":
		if !security.Can(roles, "OWN_PAYSLIP_VIEW") {
			s.fail(w, 403)
			return
		}
		slips, e := list(r.Context(), s.db, `SELECT payroll_period,gross_salary::text,pph21::text,net_pay::text,bonus::text,thr::text,d.total_deductions::text FROM payroll_details d JOIN payroll_runs r ON r.id=d.id_payroll_run JOIN employees e ON e.id=id_employee WHERE e.id_user=$1 AND e.active AND r.status='POSTED' ORDER BY payroll_period DESC`, user.id)
		if e != nil {
			s.fail(w, 500)
			return
		}
		s.accountPage(w, r, "personal", obj{"Slips": slips}, 200)
	case "/settings":
		if !security.Can(roles, "SETTINGS_VIEW") {
			s.fail(w, 403)
			return
		}
		s.accountPage(w, r, "settings", obj{"CanEdit": security.Can(roles, "SETTINGS_EDIT")}, 200)
	default:
		s.fail(w, 404)
	}
}
func (s *Server) login(w http.ResponseWriter, r *http.Request, protection TurnstileConfig) {
	var u session
	var hash string
	var forced, enabled bool
	username := r.PostForm.Get("username")
	now := time.Now()
	if _, lock := s.attempts.Status(username, now); lock > 0 || !s.limits.Allow("login:"+clientIP(r), 10, time.Minute, now) {
		s.fail(w, 429)
		return
	}
	if !s.loginChallenge(w, r, protection) {
		return
	}
	err := s.db.QueryRow(r.Context(), `SELECT id::text,password,password_change_required,mfa_enabled,coalesce(credentials_changed_at::text,'') FROM users
 WHERE username=$1 AND active AND deleted_at IS NULL`, username).Scan(&u.id, &hash, &forced, &enabled, &u.stamp)
	if err != nil {
		hash = dummyHash
	}
	match := bcrypt.CompareHashAndPassword([]byte(hash), []byte(r.PostForm.Get("password"))) == nil
	if err != nil || !match {
		s.attempts.Failure(username, now)
		s.render(w, r, "login", "Username atau password salah", 401)
		return
	}
	s.attempts.Success(username)
	if err := s.forget(w, r, session{}); err != nil {
		s.fail(w, 503)
		return
	}
	u.remember = s.cfg.Remember.Enabled && !forced && r.PostForm.Get("remember") == "on"
	if u.remember && !enabled {
		_, roles, _, _, err := s.sessionIdentity(r, u)
		if err != nil {
			s.fail(w, 503)
			return
		}
		if !s.required(roles) {
			if s.cfg.Remember.RequireMFA {
				u.remember = false
			} else if !s.issueRemember(w, r, &u) {
				return
			}
		}
	}
	s.startSession(w, r, u)
	if enabled {
		redirect(w, r, "/mfa-verify")
		return
	}
	if forced {
		redirect(w, r, "/account/password")
	} else {
		redirect(w, r, "/dashboard")
	}
}

var dummyHash = func() string {
	b, _ := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	return string(b)
}()

func clientIP(r *http.Request) string { ip, _, _ := net.SplitHostPort(r.RemoteAddr); return ip }
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u session) {
	id := rand.Text()
	u.started = time.Now()
	u.until = u.started.Add(30 * time.Minute)
	u.agent = browserName(r)
	u.publicID = rand.Text()
	s.mu.Lock()
	for key, old := range s.sessions {
		if time.Now().After(old.until) {
			delete(s.sessions, key)
		}
	}
	delete(s.sessions, cookie(r, "sid"))
	s.sessions[id] = u
	s.mu.Unlock()
	s.cookie(w, r, "sid", id, 0)
	token := rand.Text()
	s.cookie(w, r, "csrf", token, 0)
	// A successful password or MFA change may render another form in this response.
	r.SetPathValue("rotatedCSRF", token)
}
