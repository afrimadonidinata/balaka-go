package web

import (
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

type account struct {
	ID, Username, FullName, Email string
	Required, Active              bool
	Roles                         []string
}

func (a account) Has(role string) bool { return slices.Contains(a.Roles, role) }

type device struct{ ID, Name, Client, Created, Last, IP string }

const selectUsers = `SELECT id::text,username,full_name,coalesce(email,''),password_change_required,active,
 ARRAY(SELECT role FROM user_roles WHERE id_user=users.id ORDER BY role)
 FROM users WHERE deleted_at IS NULL`

var uuid = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func (s *Server) users(w http.ResponseWriter, r *http.Request, self, actor string) {
	ctx := r.Context()
	data := map[string]any{"Roles": []string{"ADMIN", "OWNER", "ACCOUNTANT", "STAFF", "AUDITOR", "CONSULTANT", "EMPLOYEE"}}
	path := strings.TrimPrefix(r.URL.Path, "/users")
	if path == "" {
		if r.Method == "POST" {
			s.saveUser(w, r, account{}, actor)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 0 || page > 1000000 {
			page = 0
		}
		search := strings.TrimSpace(r.URL.Query().Get("search"))
		link := func(page int) string {
			return "/users?search=" + url.QueryEscape(search) + "&page=" + strconv.Itoa(page)
		}
		if page > 0 {
			data["Prev"] = link(page - 1)
		}
		rows, err := s.db.Query(ctx, selectUsers+" AND (username ILIKE '%'||$1||'%' OR full_name ILIKE '%'||$1||'%' OR email ILIKE '%'||$1||'%') ORDER BY username LIMIT 21 OFFSET $2", search, 20*page)
		if err != nil {
			s.fail(w, 500)
			return
		}
		users, err := pgx.CollectRows(rows, pgx.RowToStructByPos[account])
		if err != nil {
			s.fail(w, 500)
			return
		}
		if len(users) > 20 {
			data["Next"] = link(page + 1)
			users = users[:20]
		}
		data["Users"] = users
		data["Search"] = search
		s.accountPage(w, r, "users", data, 200)
		return
	}
	if path == "/new" && r.Method == "GET" {
		data["User"] = account{Active: true}
		s.accountPage(w, r, "edit", data, 200)
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !uuid.MatchString(id) {
		s.fail(w, 404)
		return
	}
	var u account
	err := s.db.QueryRow(ctx, selectUsers+" AND id=$1", id).Scan(&u.ID, &u.Username, &u.FullName, &u.Email, &u.Required, &u.Active, &u.Roles)
	if err != nil {
		s.fail(w, 404)
		return
	}
	data["Self"] = id == self
	data["User"] = u
	detail := "/users/" + id
	if action == "change-password" {
		if self == id {
			redirect(w, r, "/account/password")
			return
		}
		if r.Method == "POST" {
			_, msg, err := s.changePassword(ctx, change{id: id, admin: actor, next: r.PostForm.Get("newPassword"), confirm: r.PostForm.Get("confirmPassword")})
			if err != nil {
				s.fail(w, 500)
				return
			}
			if msg == "" {
				redirect(w, r, detail)
				return
			}
			data["Error"] = msg
		}
		s.accountPage(w, r, "admin-password", data, 200)
		return
	}
	if r.Method == "POST" {
		switch {
		case action == "":
			if self == id {
				s.fail(w, 403)
				return
			}
			s.saveUser(w, r, u, actor)
			return
		case action == "toggle-active" || action == "delete":
			if id == self {
				s.fail(w, 403)
				return
			}
			err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE users SET active=CASE WHEN $2 THEN false ELSE NOT active END,deleted_at=CASE WHEN $2 THEN now() ELSE NULL END,credentials_changed_at=clock_timestamp(),updated_at=now(),row_version=row_version+1 WHERE id=$1 AND deleted_at IS NULL`, id, action == "delete"); err != nil {
					return err
				}
				return revoke(ctx, tx, id, actor)
			})
			if err != nil {
				s.fail(w, 500)
				return
			}
			redirect(w, r, "/users")
			return
		case action == "mfa-reset":
			if id == self {
				s.fail(w, 403)
				return
			}
			err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				result, err := tx.Exec(ctx, `UPDATE users SET mfa_enabled=false,mfa_secret=NULL,mfa_last_used_step=NULL,
 credentials_changed_at=clock_timestamp(),row_version=row_version+1 WHERE id=$1 AND mfa_enabled`, id)
				if err != nil || result.RowsAffected() == 0 {
					return err
				}
				if _, err := tx.Exec(ctx, "DELETE FROM user_mfa_recovery_codes WHERE id_user=$1", id); err != nil {
					return err
				}
				return revoke(ctx, tx, id, actor)
			})
			if err != nil {
				s.fail(w, 500)
				return
			}
		case action == "send-password-reset":
			if s.cfg.SendReset == nil || u.Email == "" {
				s.fail(w, 503)
				return
			}
			if err := s.issueReset(ctx, u.Email, actor); err != nil {
				s.fail(w, 503)
				return
			}
		case action == "revoke-all-sessions" || strings.HasPrefix(action, "revoke-session/"):
			token := strings.TrimPrefix(action, "revoke-session/")
			if action == "revoke-all-sessions" {
				token = ""
			} else if !uuid.MatchString(token) {
				s.fail(w, 400)
				return
			}
			_, err = s.db.Exec(ctx, "UPDATE device_tokens SET revoked_at=now(),revoked_by=$1 WHERE id_user=$2 AND revoked_at IS NULL AND ($3='' OR id::text=$3)", actor, id, token)
			if err != nil {
				s.fail(w, 500)
				return
			}
		default:
			s.fail(w, 404)
			return
		}
		redirect(w, r, detail)
		return
	}
	if action == "edit" {
		if self == id {
			s.fail(w, 403)
			return
		}
		s.accountPage(w, r, "edit", data, 200)
		return
	}
	if action != "" {
		s.fail(w, 404)
		return
	}
	rows, err := s.db.Query(ctx, `SELECT id::text,coalesce(device_name,'-'),client_id,to_char(created_at,'DD/MM/YYYY HH24:MI'),
 coalesce(to_char(last_used_at,'DD/MM/YYYY HH24:MI'),'-'),coalesce(last_used_ip,'-') FROM device_tokens
 WHERE id_user=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now()) ORDER BY created_at DESC`, id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	devices, err := pgx.CollectRows(rows, pgx.RowToStructByPos[device])
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["Devices"] = devices
	s.accountPage(w, r, "detail", data, 200)
}

func (s *Server) saveUser(w http.ResponseWriter, r *http.Request, u account, actor string) {
	ctx := r.Context()
	f := r.PostForm
	roles := f["selectedRoles"]
	for _, role := range roles {
		if !security.KnownRole(role) {
			s.fail(w, 400)
			return
		}
	}
	name, full, email := strings.TrimSpace(f.Get("username")), strings.TrimSpace(f.Get("fullName")), strings.TrimSpace(f.Get("email"))
	address, err := mail.ParseAddress(email)
	if len(roles) == 0 || name == "" || full == "" || len(name) > 100 || len(full) > 255 || len(email) > 255 || email != "" && (err != nil || address.Address != email) {
		s.fail(w, 400)
		return
	}
	var hash string
	if u.ID == "" {
		var msg string
		hash, msg = newHash(f.Get("password"), f.Get("confirmPassword"))
		if msg != "" {
			http.Error(w, msg, 400)
			return
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if u.ID == "" {
			err := tx.QueryRow(ctx, `INSERT INTO users(id,username,full_name,email,active,password,password_change_required,created_by)
 VALUES(gen_random_uuid(),$1,$2,NULLIF($3,''),$4,$5,true,$6) RETURNING id::text`, name, full, email, f.Has("active"), hash, actor).Scan(&u.ID)
			if err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE users SET username=$6,full_name=$1,email=NULLIF($2,''),active=$3,
 credentials_changed_at=clock_timestamp(),row_version=row_version+1,updated_at=now(),updated_by=$4 WHERE id=$5`, full, email, f.Has("active"), actor, u.ID, name); err != nil {
				return err
			}
			if err := revoke(ctx, tx, u.ID, actor); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM user_roles WHERE id_user=$1", u.ID); err != nil {
				return err
			}
		}
		for _, role := range roles {
			if _, err := tx.Exec(ctx, "INSERT INTO user_roles(id,id_user,role,created_by) VALUES(gen_random_uuid(),$1,$2,$3)", u.ID, role, actor); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.fail(w, 409)
		return
	}
	redirect(w, r, "/users")
}
