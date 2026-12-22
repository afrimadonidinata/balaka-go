package web

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/skip2/go-qrcode"
)

func (s *Server) required(roles []string) bool {
	for _, role := range roles {
		if slices.Contains(s.cfg.RequiredRoles, role) {
			return true
		}
	}
	return false
}

// Build the SVG from numeric module coordinates only. The URI never enters markup.
func enrollmentQR(secret, username string) (template.URL, error) {
	uri := "otpauth://totp/Balaka:" + url.PathEscape(username) + "?secret=" + secret + "&issuer=Balaka&algorithm=SHA1&digits=6&period=30"
	qr, err := qrcode.New(uri, qrcode.Medium)
	if err != nil {
		return "", err
	}
	grid := qr.Bitmap()
	var svg strings.Builder
	fmt.Fprintf(&svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="100%%" height="100%%" fill="white"/><path fill="#000" d="`, len(grid), len(grid))
	for y, row := range grid {
		for x, on := range row {
			if on {
				fmt.Fprintf(&svg, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	svg.WriteString(`"/></svg>`)
	return template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg.String()))), nil
}

func recoveryHash(code string) string {
	return digest(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code)))
}

func rotateCodes(ctx context.Context, tx pgx.Tx, id string) ([]string, error) {
	if _, err := tx.Exec(ctx, "DELETE FROM user_mfa_recovery_codes WHERE id_user=$1", id); err != nil {
		return nil, err
	}
	codes := make([]string, 10)
	for i := range codes {
		raw := security.RandomBase32(10)
		codes[i] = raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:]
		_, err := tx.Exec(ctx, "INSERT INTO user_mfa_recovery_codes(id,id_user,code_hash) VALUES(gen_random_uuid(),$1,$2)", id, recoveryHash(raw))
		if err != nil {
			return nil, err
		}
	}
	return codes, nil
}

var invalidCode = errors.New("invalid second factor")

// Keep replay diagnostics internal. HTTP clients receive the same invalid-code response.
var replayedCode = fmt.Errorf("%w: already consumed", invalidCode)

func (s *Server) startEnrollment(enabled bool) (string, error) {
	if enabled {
		return "", invalidCode
	}
	if err := security.ValidateEncryptionKey(s.cfg.Key); err != nil {
		return "", err
	}
	return security.RandomBase32(20), nil
}

// Lock the account until the matching time step or recovery code has been consumed.
func (s *Server) factor(ctx context.Context, u *session, action, code, recovery string) ([]string, error) {
	var codes []string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var encrypted string
		var enabled bool
		var last int64
		err := tx.QueryRow(ctx, `SELECT coalesce(mfa_secret,''),mfa_enabled,coalesce(mfa_last_used_step,-1)
 FROM users WHERE id=$1 AND active AND deleted_at IS NULL AND coalesce(credentials_changed_at::text,'')=$2 FOR UPDATE`, u.id, u.stamp).Scan(&encrypted, &enabled, &last)
		if err != nil {
			return err
		}
		if action == "enable" {
			if enabled || u.pending == "" {
				return invalidCode
			}
			encrypted, err = security.Seal(s.cfg.Key, u.pending)
			if err != nil {
				return err
			}
		} else if !enabled {
			return invalidCode
		}
		if recovery != "" && action == "verify" {
			result, err := tx.Exec(ctx, `UPDATE user_mfa_recovery_codes SET used_at=now() WHERE id_user=$1 AND code_hash=$2 AND used_at IS NULL`, u.id, recoveryHash(recovery))
			if err != nil {
				return err
			}
			if result.RowsAffected() != 1 {
				return invalidCode
			}
			return nil
		}
		secret, err := security.Open(s.cfg.Key, encrypted)
		if err != nil {
			return err
		}
		step, ok := security.MatchStep(secret, strings.TrimSpace(code), time.Now().Unix()/30, -1)
		if !ok {
			return invalidCode
		}
		if step <= last {
			return replayedCode
		}
		switch action {
		case "enable", "disable":
			enable := action == "enable"
			err = tx.QueryRow(ctx, `UPDATE users SET mfa_enabled=$2,mfa_secret=CASE WHEN $2 THEN $3::varchar ELSE NULL END,
 mfa_last_used_step=CASE WHEN $2 THEN $4::bigint ELSE NULL END,credentials_changed_at=clock_timestamp(),row_version=row_version+1
 WHERE id=$1 RETURNING credentials_changed_at::text`, u.id, enable, encrypted, step).Scan(&u.stamp)
			if err != nil {
				return err
			}
			if err := revoke(ctx, tx, u.id, "mfa"); err != nil {
				return err
			}
			if !enable {
				_, err = tx.Exec(ctx, "DELETE FROM user_mfa_recovery_codes WHERE id_user=$1", u.id)
				return err
			}
		default:
			if _, err = tx.Exec(ctx, "UPDATE users SET mfa_last_used_step=$2 WHERE id=$1", u.id, step); err != nil {
				return err
			}
		}
		if action == "enable" || action == "recovery-codes" {
			codes, err = rotateCodes(ctx, tx, u.id)
		}
		return err
	})
	return codes, err
}

func (s *Server) pendingMFA(w http.ResponseWriter, r *http.Request, stage, target string) {
	if r.Header.Values("HX-Request") != nil || strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("X-Mfa-Required", stage)
		s.fail(w, http.StatusForbidden)
		return
	}
	redirect(w, r, target)
}

func (s *Server) mfaSettings(w http.ResponseWriter, r *http.Request, u session, username string, data map[string]any, enabled bool) {
	if !enabled {
		qr, err := enrollmentQR(u.pending, username)
		if err != nil {
			s.fail(w, 500)
			return
		}
		data["QR"] = qr
		data["Secret"] = u.pending
	} else {
		var remaining int
		if err := s.db.QueryRow(r.Context(), "SELECT count(*) FROM user_mfa_recovery_codes WHERE id_user=$1 AND used_at IS NULL", u.id).Scan(&remaining); err != nil {
			s.fail(w, 500)
			return
		}
		data["Remaining"] = remaining
	}
	s.accountPage(w, r, "mfa", data, 200)
}

func (s *Server) mfa(w http.ResponseWriter, r *http.Request, u session, username string, enabled, required bool) {
	path := r.URL.Path
	data := map[string]any{"Enabled": enabled, "Required": required, "Username": username}
	ctx := r.Context()
	if r.Method == "GET" {
		// The settings link is reachable while waiting, but must not expose
		// management actions or recovery state before verification.
		if path == "/settings/mfa" && enabled && !u.verified {
			path = "/mfa-verify"
		}
		switch path {
		case "/mfa-verify":
			if !enabled || u.verified {
				redirect(w, r, "/")
				return
			}
			s.accountPage(w, r, "verify", data, 200)
			return
		case "/settings/mfa":
			if !enabled && !required && strings.TrimSpace(s.cfg.Key) == "" {
				data["Unavailable"] = true
				s.accountPage(w, r, "mfa", data, 200)
				return
			}
			if !enabled && u.pending == "" {
				secret, err := s.startEnrollment(enabled)
				if err != nil {
					s.fail(w, 500)
					return
				}
				u.pending = secret
				sid := cookie(r, "sid")
				s.mu.Lock()
				if _, active := s.sessions[sid]; active {
					s.sessions[sid] = u
				}
				s.mu.Unlock()
			}
			s.mfaSettings(w, r, u, username, data, enabled)
			return
		default:
			s.fail(w, 404)
			return
		}
	}
	action := strings.TrimPrefix(path, "/settings/mfa/")
	switch action {
	case "/mfa-verify":
		action = "verify"
	case "disable":
		if required {
			s.fail(w, 403)
			return
		}
	case "enable", "recovery-codes":
	default:
		s.fail(w, 404)
		return
	}
	limit := s.cfg.MFAMaxAttempts
	if limit <= 0 {
		limit = 5
	}
	if !s.limits.Allow("mfa:"+u.id, limit, 15*time.Minute, time.Now()) {
		if action == "verify" {
			data["Error"] = "Terlalu banyak percobaan. Coba lagi nanti."
			s.accountPage(w, r, "verify", data, 200)
		} else {
			s.fail(w, 429)
		}
		return
	}
	codes, err := s.factor(ctx, &u, action, r.PostForm.Get("code"), r.PostForm.Get("recoveryCode"))
	if err != nil {
		if !errors.Is(err, invalidCode) {
			s.fail(w, 500)
			return
		}
		if action == "verify" {
			data["Error"] = "Kode tidak valid"
			s.accountPage(w, r, "verify", data, 200)
		} else if (action == "enable" && !enabled && u.pending != "") || (action == "recovery-codes" && enabled) {
			data["Error"] = "Kode tidak valid"
			s.mfaSettings(w, r, u, username, data, enabled)
		} else {
			redirect(w, r, "/settings/mfa?error")
		}
		return
	}
	s.limits.Clear("mfa:" + u.id)
	u.pending = ""
	u.verified = action != "disable"
	if action == "disable" || action == "enable" {
		u.device = ""
		setRemember(w, "", -1)
	}
	if (action == "verify" || action == "enable") && !s.issueRemember(w, r, &u) {
		return
	}
	s.startSession(w, r, u)
	if action == "verify" {
		redirect(w, r, "/")
		return
	}
	if action == "disable" {
		redirect(w, r, "/settings/mfa")
		return
	}
	data["Codes"] = codes
	s.accountPage(w, r, "mfa", data, 200)
}
