package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type resetSender func(address, token string) error

func digest(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func newHash(next, confirm string) (string, string) {
	if next != confirm {
		return "", "Password tidak cocok"
	}
	if errs := security.ValidatePassword(next); len(errs) > 0 {
		return "", errs.Message()
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return "", "Password maksimal 72 byte"
	}
	return string(hash), ""
}

// All credential mutations lock the user first, then invalidate outstanding links and devices.
func revoke(ctx context.Context, tx pgx.Tx, id, actor string) error {
	// The table is absent on installations that have never enabled Remember Me.
	var present bool
	if err := tx.QueryRow(ctx, "SELECT to_regclass('balaka_remember') IS NOT NULL").Scan(&present); err != nil {
		return err
	}
	if present {
		if _, err := tx.Exec(ctx, "DELETE FROM balaka_remember WHERE user_id=$1", id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE password_reset_tokens SET invalidated_at=now()
 WHERE id_user=$1 AND used_at IS NULL AND invalidated_at IS NULL`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE device_tokens SET revoked_at=now(),revoked_by=$2 WHERE id_user=$1 AND revoked_at IS NULL`, id, actor)
	return err
}

type change struct{ id, current, next, confirm, token, admin string }

func (s *Server) changePassword(ctx context.Context, c change) (session, string, error) {
	var u session
	var msg string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var hash, actor string
		err := tx.QueryRow(ctx, `SELECT id::text,password,username FROM users WHERE id=$1 AND active AND deleted_at IS NULL FOR UPDATE`, c.id).Scan(&u.id, &hash, &actor)
		if err != nil {
			return err
		}
		switch {
		case c.token != "":
			result, err := tx.Exec(ctx, `UPDATE password_reset_tokens SET used_at=clock_timestamp() WHERE token_hash=$1 AND id_user=$2
 AND used_at IS NULL AND invalidated_at IS NULL AND expires_at>clock_timestamp()`, digest(c.token), c.id)
			if err != nil {
				return err
			}
			if result.RowsAffected() != 1 {
				msg = "Tautan reset tidak valid."
				return pgx.ErrNoRows
			}
		case c.admin != "":
			actor = c.admin
		default:
			if bcrypt.CompareHashAndPassword([]byte(hash), []byte(c.current)) != nil {
				msg = "Password saat ini salah"
				return pgx.ErrNoRows
			}
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(c.next)) == nil {
			msg = "Password baru harus berbeda dari password saat ini"
			return pgx.ErrNoRows
		}
		var next string
		next, msg = newHash(c.next, c.confirm)
		if msg != "" {
			return pgx.ErrNoRows
		}
		if err = tx.QueryRow(ctx, `UPDATE users SET password=$1,password_change_required=$2,credentials_changed_at=clock_timestamp(),
 row_version=row_version+1,updated_at=now() WHERE id=$3 RETURNING credentials_changed_at::text`, next, c.admin != "", c.id).Scan(&u.stamp); err != nil {
			return err
		}
		return revoke(ctx, tx, c.id, actor)
	})
	if msg != "" && errors.Is(err, pgx.ErrNoRows) {
		return session{}, msg, nil
	}
	return u, msg, err
}

func (s *Server) password(w http.ResponseWriter, r *http.Request, u session, forced bool) {
	data := map[string]any{"Forced": forced}
	if r.Method == "POST" {
		f := r.PostForm
		updated, msg, err := s.changePassword(r.Context(), change{id: u.id, current: f.Get("currentPassword"), next: f.Get("newPassword"), confirm: f.Get("confirmPassword")})
		if err != nil {
			s.fail(w, 500)
			return
		}
		if msg != "" {
			data["Error"] = msg
		} else {
			setRemember(w, "", -1)
			updated.verified = u.verified
			updated.link = u.link
			s.startSession(w, r, updated)
			if forced {
				redirect(w, r, "/")
				return
			}
			data["Success"] = true
		}
	}
	s.accountPage(w, r, "password", data, 200)
}

func (s *Server) issueReset(ctx context.Context, address, actor string) error {
	token := rand.Text() + rand.Text()
	var email string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text,email FROM users WHERE active AND deleted_at IS NULL AND lower(email)=lower($1) FOR UPDATE`, address).Scan(&id, &email)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE password_reset_tokens SET invalidated_at=now() WHERE id_user=$1 AND used_at IS NULL AND invalidated_at IS NULL`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO password_reset_tokens(id_user,token_hash,expires_at,requested_by)
 VALUES($1,$2,now()+interval '30 minutes',$3)`, id, digest(token), actor)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.cfg.SendReset(email, token)
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{}
	if s.cfg.SendReset == nil {
		s.accountPage(w, r, "unavailable", data, 503)
		return
	}
	ctx := r.Context()
	if r.URL.Path == "/forgot-password" {
		if r.Method == "GET" {
			data["Sent"] = r.URL.Query().Has("sent")
			s.accountPage(w, r, "forgot", data, 200)
			return
		}
		address := strings.ToLower(strings.TrimSpace(r.PostForm.Get("email")))
		now := time.Now()
		if !s.limits.Allow("reset-ip:"+clientIP(r), 10, time.Hour, now) || !s.limits.Allow("reset-mail:"+digest(address), 3, time.Hour, now) {
			s.fail(w, 429)
			return
		}
		// Identical public response for unknown accounts and unavailable delivery.
		if err := s.issueReset(ctx, address, "self"); err != nil {
			log.Print("password reset delivery failed")
		}
		redirect(w, r, "/forgot-password?sent")
		return
	}
	token := r.URL.Query().Get("token")
	if r.Method == "POST" {
		token = r.PostForm.Get("token")
	}
	var id, reason string
	err := s.db.QueryRow(ctx, `SELECT id_user::text,CASE WHEN used_at IS NOT NULL THEN 'Tautan reset ini sudah dipakai. Minta tautan baru bila perlu.'
 WHEN invalidated_at IS NOT NULL THEN 'Tautan reset ini digantikan oleh permintaan yang lebih baru. Gunakan tautan di email terakhir.'
 WHEN expires_at<=now() THEN 'Tautan reset ini sudah kedaluwarsa. Minta tautan baru.' ELSE '' END
 FROM password_reset_tokens WHERE token_hash=$1`, digest(token)).Scan(&id, &reason)
	if err != nil || reason != "" {
		if reason == "" {
			reason = "Tautan reset tidak valid."
		}
		data["LinkError"] = reason
		s.accountPage(w, r, "reset", data, 400)
		return
	}
	data["Token"] = token
	if r.Method == "POST" {
		_, msg, err := s.changePassword(ctx, change{id: id, token: token, next: r.PostForm.Get("newPassword"), confirm: r.PostForm.Get("confirmPassword")})
		if err != nil {
			s.fail(w, 500)
			return
		}
		if msg == "" {
			redirect(w, r, "/login?reset")
			return
		}
		data["Error"] = msg
	}
	s.accountPage(w, r, "reset", data, 200)
}
