package web

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type OIDCConfig struct {
	Mode, Issuer, Origin, ClientID, Secret, Name, Scopes, Auth string
	transport                                                  http.RoundTripper
}

func (c OIDCConfig) active() bool { return c.Mode == "hybrid" || c.Mode == "sso" }
func httpsURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "?#")
}
func (c *OIDCConfig) validate() error {
	if c.Mode == "" || c.Mode == "local" {
		return nil
	}
	if c.Name == "" {
		c.Name = "SSO"
	}
	if c.Scopes == "" {
		c.Scopes = "openid"
	}
	if c.Auth == "" {
		c.Auth = "client_secret_basic"
	}
	if !c.active() || !httpsURL(c.Issuer) || len(c.Issuer) > 1024 || !httpsURL(c.Origin) || strings.Contains(strings.TrimPrefix(c.Origin, "https://"), "/") || c.ClientID == "" || c.Secret == "" || !slices.Contains(strings.Fields(c.Scopes), "openid") || (c.Auth != "client_secret_basic" && c.Auth != "client_secret_post") {
		return errors.New("invalid OIDC configuration")
	}
	return nil
}

type loginFlow struct {
	state, nonce, verifier string
	expires                time.Time
	client                 oauth2.Config
	provider               *oidc.Provider
}

func (c OIDCConfig) discover(ctx context.Context) (loginFlow, error) {
	p, err := oidc.NewProvider(ctx, c.Issuer)
	if err != nil {
		return loginFlow{}, err
	}
	ep := p.Endpoint()
	var meta struct {
		Keys string `json:"jwks_uri"`
	}
	if p.Claims(&meta) != nil || !httpsURL(meta.Keys) || !httpsURL(ep.AuthURL) || !httpsURL(ep.TokenURL) {
		return loginFlow{}, errors.New("invalid discovery endpoints")
	}
	ep.AuthStyle = oauth2.AuthStyleInHeader
	if c.Auth == "client_secret_post" {
		ep.AuthStyle = oauth2.AuthStyleInParams
	}
	return loginFlow{state: rand.Text(), nonce: rand.Text(), verifier: oauth2.GenerateVerifier(), expires: time.Now().Add(5 * time.Minute), provider: p, client: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.Secret, Endpoint: ep, RedirectURL: c.Origin + "/auth/oidc/callback", Scopes: strings.Fields(c.Scopes)}}, nil
}
func (f loginFlow) subject(ctx context.Context, q url.Values) (string, error) {
	invalid := errors.New("invalid login")
	if !time.Now().Before(f.expires) || q.Has("error") || len(q["state"]) != 1 || q.Get("state") != f.state || len(q["code"]) != 1 || q.Get("code") == "" {
		return "", invalid
	}
	tok, err := f.client.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(f.verifier))
	if err != nil {
		return "", invalid
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := f.provider.Verifier(&oidc.Config{ClientID: f.client.ClientID, SupportedSigningAlgs: []string{oidc.RS256}}).Verify(ctx, raw)
	if err != nil || id.Nonce != f.nonce || id.Subject == "" || len(id.Subject) > 255 || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		return "", invalid
	}
	var claims struct {
		AZP string `json:"azp"`
	}
	if id.Claims(&claims) != nil || ((len(id.Audience) > 1 || claims.AZP != "") && claims.AZP != f.client.ClientID) {
		return "", invalid
	}
	return id.Subject, nil
}

const flowCookie = "__Host-balaka-login"

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request, protection TurnstileConfig) {
	protected := r.URL.Path == "/auth/oidc/login" && protection.SiteKey != ""
	if !s.cfg.OIDC.active() || (protected && r.Method != "POST") || (!protected && r.Method != "GET") {
		s.fail(w, 404)
		return
	}
	if !s.limits.Allow("oidc:"+clientIP(r), 30, time.Minute, time.Now()) {
		s.fail(w, 429)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, &http.Client{Transport: s.cfg.OIDC.transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
	if r.URL.Path == "/auth/oidc/login" {
		if !s.loginChallenge(w, r, protection) {
			return
		}
		f, err := s.cfg.OIDC.discover(ctx)
		if err != nil {
			log.Print("oidc discovery failed")
			s.fail(w, 503)
			return
		}
		key := rand.Text()
		s.mu.Lock()
		for k, v := range s.flows {
			if time.Now().After(v.expires) {
				delete(s.flows, k)
			}
		}
		delete(s.flows, cookie(r, flowCookie))
		if len(s.flows) >= 2048 {
			s.mu.Unlock()
			s.fail(w, 429)
			return
		}
		s.flows[key] = f
		s.mu.Unlock()
		s.cookie(w, r, flowCookie, key, 300)
		target := f.client.AuthCodeURL(f.state, oidc.Nonce(f.nonce), oauth2.S256ChallengeOption(f.verifier))
		if protected {
			// Finish the same-origin POST before navigating to the IdP under form-action 'self'.
			w.Header().Set("Referrer-Policy", "no-referrer")
			_ = view.ExecuteTemplate(w, "oidc-continue", target)
			return
		}
		redirect(w, r, target)
		return
	}
	key := cookie(r, flowCookie)
	s.mu.Lock()
	f := s.flows[key]
	delete(s.flows, key)
	s.mu.Unlock()
	s.cookie(w, r, flowCookie, "", -1)
	sub, err := f.subject(ctx, r.URL.Query())
	if err != nil {
		log.Print("oidc callback denied")
		s.fail(w, 403)
		return
	}
	u, proof, err := s.resolveIdentity(ctx, sub)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if proof != "" {
		log.Print("oidc unlinked or inactive")
		s.accountPage(w, r, "link-request", map[string]any{"Proof": proof, "Subject": sub}, 403)
		return
	}
	log.Printf("oidc identity verified user=%s", u.id)
	if err := s.forget(w, r, session{}); err != nil {
		s.fail(w, 503)
		return
	}
	s.startSession(w, r, u)
	redirect(w, r, "/dashboard")
}
