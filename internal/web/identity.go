package web

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// These additive Go tables leave the shared Java Flyway history intact.
func ensureIdentities(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `
CREATE TABLE IF NOT EXISTS oidc_links (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 issuer text COLLATE "C" NOT NULL, subject text COLLATE "C" NOT NULL,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 UNIQUE(issuer,subject), UNIQUE(issuer,user_id));
CREATE TABLE IF NOT EXISTS oidc_requests (
 proof text PRIMARY KEY, issuer text COLLATE "C" NOT NULL, subject text COLLATE "C" NOT NULL,
 expires timestamptz NOT NULL DEFAULT now()+interval '10 minutes');`)
	return err
}

func (s *Server) resolveIdentity(ctx context.Context, sub string) (session, string, error) {
	var u session
	err := s.db.QueryRow(ctx, `SELECT l.id::text,u.id::text,coalesce(u.credentials_changed_at::text,'')
FROM oidc_links l JOIN users u ON u.id=l.user_id
WHERE issuer=$1 AND subject=$2 AND u.active AND u.deleted_at IS NULL`, s.cfg.OIDC.Issuer, sub).Scan(&u.link, &u.id, &u.stamp)
	if !errors.Is(err, pgx.ErrNoRows) {
		return u, "", err
	}
	proof := rand.Text()
	_, err = s.db.Exec(ctx, `WITH expired AS (DELETE FROM oidc_requests WHERE expires<=now())
INSERT INTO oidc_requests(proof,issuer,subject) VALUES($1,$2,$3)`, digest(proof), s.cfg.OIDC.Issuer, sub)
	return u, proof, err
}

func (s *Server) changeLink(ctx context.Context, actor, username, proof, revoke string) error {
	var target string
	action := "approve"
	issuer := s.cfg.OIDC.Issuer
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE oidc_links IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		if revoke != "" {
			action = "revoke"
			// An administrator cannot remove their own recovery path.
			err := tx.QueryRow(ctx, `DELETE FROM oidc_links WHERE id=$1 AND issuer=$2 AND user_id<>$3 RETURNING user_id::text,subject`, revoke, issuer, actor).Scan(&target, &proof)
			if err != nil {
				return err
			}
			var stranded bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM user_roles WHERE id_user=$1 AND role='ADMIN')
AND NOT EXISTS(SELECT FROM oidc_links l JOIN users u ON u.id=l.user_id JOIN user_roles r ON r.id_user=u.id
WHERE l.issuer=$2 AND u.active AND u.deleted_at IS NULL AND r.role='ADMIN')`, target, issuer).Scan(&stranded)
			if err != nil || stranded {
				return errors.New("cannot revoke last administrator")
			}
			_, err = tx.Exec(ctx, `DELETE FROM oidc_requests WHERE issuer=$1 AND subject=$2`, issuer, proof)
			return err
		}
		return tx.QueryRow(ctx, `WITH request AS (
DELETE FROM oidc_requests WHERE proof=$1 AND issuer=$2 AND expires>now() RETURNING issuer,subject)
INSERT INTO oidc_links(issuer,subject,user_id)
SELECT issuer,subject,u.id FROM request CROSS JOIN users u WHERE u.username=$3 AND u.active AND u.deleted_at IS NULL
RETURNING user_id::text`, digest(proof), issuer, username).Scan(&target)
	})
	log.Printf("oidc action=%s actor=%s target=%s success=%t", action, actor, target, err == nil)
	return err
}

type linkedAccount struct{ ID, User, Subject string }

func (s *Server) links(w http.ResponseWriter, r *http.Request, u session, roles []string) {
	if !s.cfg.OIDC.active() || !slices.Contains(roles, "ADMIN") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		var hash string
		if !s.limits.Allow("reauth:"+u.id, 5, time.Minute, time.Now()) ||
			s.db.QueryRow(ctx, "SELECT password FROM users WHERE id=$1", u.id).Scan(&hash) != nil ||
			bcrypt.CompareHashAndPassword([]byte(hash), []byte(r.PostForm.Get("password"))) != nil {
			log.Printf("oidc reauthentication denied actor=%s", u.id)
			s.fail(w, 403)
			return
		}
		if s.changeLink(ctx, u.id, r.PostForm.Get("username"), r.PostForm.Get("proof"), r.PostForm.Get("revoke")) != nil {
			s.fail(w, 409)
			return
		}
		redirect(w, r, "/settings/identities")
		return
	}
	rows, err := s.db.Query(ctx, `SELECT l.id::text,u.username,l.subject FROM oidc_links l JOIN users u ON u.id=l.user_id WHERE l.issuer=$1 ORDER BY u.username`, s.cfg.OIDC.Issuer)
	if err != nil {
		s.fail(w, 500)
		return
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linkedAccount])
	if err != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, "links", map[string]any{"Links": links, "Issuer": s.cfg.OIDC.Issuer}, 200)
}
