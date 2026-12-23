package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const siteVerify = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

type TurnstileConfig struct {
	SiteKey, SecretKey string
	hostname           string
	transport          http.RoundTripper
}

func (c *TurnstileConfig) configure(origin string) error {
	c.SiteKey = strings.TrimSpace(c.SiteKey)
	c.SecretKey = strings.TrimSpace(c.SecretKey)
	if (c.SiteKey == "") != (c.SecretKey == "") {
		return errors.New("set both APP_TURNSTILE_SITE_KEY and APP_TURNSTILE_SECRET_KEY")
	}
	if c.SiteKey != "" && c.SiteKey == c.SecretKey {
		return errors.New("Turnstile site and secret keys must differ")
	}
	if c.SiteKey != "" && origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" {
			return errors.New("invalid APP_BASE_URL for Turnstile")
		}
		c.hostname = u.Hostname()
	}
	return nil
}

func (c TurnstileConfig) verify(r *http.Request) bool {
	tokens := r.PostForm["cf-turnstile-response"]
	if len(tokens) != 1 || strings.TrimSpace(tokens[0]) == "" || len(tokens[0]) > 2048 {
		return false
	}
	form := url.Values{"secret": {c.SecretKey}, "response": {tokens[0]}}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, siteVerify, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := http.Client{Transport: c.transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var result struct {
		Success          bool
		Hostname, Action string
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || len(body) > 16384 || json.Unmarshal(body, &result) != nil {
		return false
	}
	host := c.hostname
	if host == "" {
		host = (&url.URL{Host: r.Host}).Hostname()
	}
	return result.Success && result.Action == "login" && host != "" && strings.EqualFold(result.Hostname, host)
}

func (s *Server) loginChallenge(w http.ResponseWriter, r *http.Request, protection TurnstileConfig) bool {
	if protection.SiteKey == "" || protection.verify(r) {
		return true
	}
	s.render(w, r, "login", "Verifikasi keamanan gagal. Silakan coba lagi.", http.StatusForbidden)
	return false
}
