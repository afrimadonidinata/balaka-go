package web

import (
	"crypto/rand"
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"golang.org/x/crypto/bcrypt"
)

func (s *Server) devices(w http.ResponseWriter, r *http.Request, uid, username string, roles []string) {
	ctx := r.Context()
	p := r.URL.Path
	d := obj{}
	post := r.Method == "POST"
	if strings.HasPrefix(p, "/settings/api-clients") {
		if !security.Can(roles, "SETTINGS_EDIT") {
			s.fail(w, 403)
			return
		}
		if post {
			if p == "/settings/api-clients" {
				f := r.PostForm
				scopes := strings.Split(f.Get("scopes"), ",")
				for i, item := range scopes {
					scopes[i] = strings.TrimSpace(item)
					if security.ScopePermissions[scopes[i]] == nil {
						s.fail(w, 400)
						return
					}
				}
				id, secret := rand.Text(), rand.Text()+rand.Text()
				hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
				if err != nil {
					s.fail(w, 500)
					return
				}
				tag, err := s.db.Exec(ctx, `INSERT INTO api_clients(client_id,client_secret_hash,name,scopes,id_user,created_by) SELECT $1,$2,$3,$4,id,$5 FROM users WHERE active AND deleted_at IS NULL AND id::text=$6 AND trim($3::varchar)<>''`, id, string(hash), f.Get("name"), strings.Join(scopes, ","), username, f.Get("user"))
				if err != nil || tag.RowsAffected() != 1 {
					s.fail(w, 400)
					return
				}
				d["ID"] = id
				d["Secret"] = secret
			} else if strings.HasSuffix(p, "/deactivate") {
				id := strings.TrimSuffix(strings.TrimPrefix(p, "/settings/api-clients/"), "/deactivate")
				_, err := s.db.Exec(ctx, `WITH inactive AS (UPDATE api_clients SET active=false WHERE id::text=$1 RETURNING client_id) UPDATE device_tokens SET revoked_at=now(),revoked_by=$2 WHERE client_id IN (SELECT client_id FROM inactive) AND revoked_at IS NULL`, id, username)
				if err != nil {
					s.fail(w, 500)
					return
				}
			} else {
				s.fail(w, 404)
				return
			}
		}
		var clients, users []obj
		if s.db.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('id',id,'client',client_id,'name',name)),'[]') FROM api_clients WHERE active`).Scan(&clients) != nil || s.db.QueryRow(ctx, `SELECT json_agg(json_build_object('id',id,'name',username)) FROM users WHERE active AND deleted_at IS NULL`).Scan(&users) != nil {
			s.fail(w, 500)
			return
		}
		d["Clients"] = clients
		d["Users"] = users
		s.accountPage(w, r, "clients", d, 200)
		return
	}
	if p == "/settings/devices" {
		if post {
			id := r.PostForm.Get("id")
			tag, err := s.db.Exec(ctx, `UPDATE device_tokens SET revoked_at=now(),revoked_by=$2 WHERE id_user=$1 AND ($3='all' OR id::text=$3) AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, uid, username, id)
			if err != nil || tag.RowsAffected() == 0 {
				s.fail(w, 404)
				return
			}
			d["Count"] = tag.RowsAffected()
		}
		var rows []obj
		if s.db.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('id',id,'name',coalesce(device_name,client_id),'client',client_id,'ip',last_used_ip,'used',last_used_at) ORDER BY created_at DESC),'[]') FROM device_tokens WHERE id_user=$1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>now())`, uid).Scan(&rows) != nil {
			s.fail(w, 500)
			return
		}
		d["Rows"] = rows
		s.accountPage(w, r, "devices", d, 200)
		return
	}
	if post && (p == "/device/authorize" || p == "/device/deny") {
		status := "AUTHORIZED"
		if p == "/device/deny" {
			status = "DENIED"
		}
		tag, err := s.db.Exec(ctx, `UPDATE device_codes SET status=$1,id_user=$2,authorized_at=now() WHERE user_code=$3 AND status='PENDING' AND expires_at>now()`, status, uid, r.PostForm.Get("userCode"))
		if err != nil || tag.RowsAffected() != 1 {
			s.fail(w, 400)
			return
		}
		redirect(w, r, "/device/success")
		return
	}
	if p == "/device/success" {
		d["Done"] = true
	} else if p == "/device" {
		code := r.URL.Query().Get("code")
		if code != "" {
			var client string
			if s.db.QueryRow(ctx, "SELECT client_id FROM device_codes WHERE user_code=$1 AND status='PENDING' AND expires_at>now()", code).Scan(&client) != nil {
				s.fail(w, 400)
				return
			}
			d["Code"] = code
			d["Client"] = client
		}
	} else {
		s.fail(w, 404)
		return
	}
	s.accountPage(w, r, "device", d, 200)
}
