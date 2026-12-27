package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var tagPathPattern = regexp.MustCompile(`^/tags/types(?:/([^/]+)/tags)?(?:/(new)|/([^/]+)/(edit|delete))?$`)

func (s *Server) tags(w http.ResponseWriter, r *http.Request, roles []string) {
	m := tagPathPattern.FindStringSubmatch(r.URL.Path)
	if m == nil || m[1] != "" && !uuid.MatchString(m[1]) || m[3] != "" && !uuid.MatchString(m[3]) {
		s.fail(w, 404)
		return
	}
	parent, id, action := m[1], m[3], m[2]+m[4]
	if (action == "" && r.Method != "GET") || (action == "delete" && r.Method != "POST") {
		s.fail(w, 405)
		return
	}
	perm := map[string]string{"new": "TAG_CREATE", "edit": "TAG_EDIT", "delete": "TAG_DELETE", "": "TAG_VIEW"}
	if !security.Can(roles, "TAG_VIEW") || !security.Can(roles, perm[action]) {
		s.fail(w, 403)
		return
	}
	base, kind, title := "/tags/types", "tag-type", "Tipe Label"
	d := obj{"Create": security.Can(roles, "TAG_CREATE"), "EditTag": security.Can(roles, "TAG_EDIT"), "DeleteTag": security.Can(roles, "TAG_DELETE")}
	ctx := r.Context()
	if parent != "" {
		var name string
		if err := s.db.QueryRow(ctx, "SELECT name FROM tag_types WHERE id=$1 AND deleted_at IS NULL", parent).Scan(&name); err != nil {
			s.fail(w, 404)
			return
		}
		d["Parent"] = name
		base, kind, title = base+"/"+parent+"/tags", "tag", "Label"
	}
	d["Base"], d["Kind"], d["Title"] = base, kind, title
	if action == "" {
		search := strings.TrimSpace(r.URL.Query().Get("search"))
		var rows []obj
		var err error
		if parent == "" {
			rows, err = list(ctx, s.db, `SELECT id,code,name,description,active FROM tag_types WHERE deleted_at IS NULL ORDER BY name,code`)
		} else {
			rows, err = list(ctx, s.db, `SELECT id,code,name,description,active FROM tags WHERE id_tag_type=$1 AND deleted_at IS NULL ORDER BY name,code`, parent)
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		status := r.URL.Query().Get("status")
		if status != "active" && status != "inactive" {
			status = ""
		}
		// Keep every authorized row available when the user clears a live filter.
		term, count := strings.ToLower(search), 0
		for _, row := range rows {
			matches := strings.Contains(strings.ToLower(row["code"].(string)), term) || strings.Contains(strings.ToLower(row["name"].(string)), term)
			if !matches || status != "" && (status == "active") != row["active"].(bool) {
				row["hidden"] = true
			} else {
				count++
			}
		}
		d["Search"], d["Rows"], d["Status"], d["Count"] = search, rows, status, count
		d["Message"] = s.tagNotice(r, base, "")
	} else {
		d["Action"] = action
		if !s.tagForm(w, r, d, parent, id, action, base) {
			return
		}
	}
	s.accountPage(w, r, "tags", d, 200)
}

func (s *Server) tagNotice(r *http.Request, path, message string) string {
	sid := cookie(r, "sid")
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.sessions[sid]
	if !ok || message == "" && u.tagPath != path {
		return ""
	}
	prior := u.tagMessage
	u.tagPath, u.tagMessage = path, message
	s.sessions[sid] = u
	return prior
}

func (s *Server) tagForm(w http.ResponseWriter, r *http.Request, d obj, parent, id, action, base string) bool {
	label, subject := "tipe label", "Tipe label"
	if parent != "" {
		label, subject = "label", "Label"
	}
	if r.Method == "GET" {
		return s.loadTagForm(w, r, d, parent, id)
	}
	item := tagInput{}
	if action != "delete" && !item.validate(r, d, label) {
		return true
	}
	message := subject + " berhasil " + map[string]string{"new": "ditambahkan", "edit": "diubah", "delete": "dihapus"}[action]
	err := s.writeTag(r, item, parent, id, action, &message)
	var dbErr *pgconn.PgError
	switch {
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		d["CodeError"] = "Kode tipe label sudah digunakan: " + item.code
		if parent != "" {
			d["CodeError"] = "Kode label sudah digunakan dalam tipe ini: " + item.code
		}
		return true
	case errors.Is(err, pgx.ErrNoRows):
		s.fail(w, 404)
	case err != nil:
		s.fail(w, 500)
	default:
		s.tagNotice(r, base, message)
		redirect(w, r, base)
	}
	return false
}

func deleteLabel(r *http.Request, tx pgx.Tx, parent, id string, message *string) error {
	ctx := r.Context()
	lock, count, remove := `SELECT id::text FROM tag_types WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, `SELECT count(*) FROM tags WHERE id_tag_type=$1 AND deleted_at IS NULL`, `UPDATE tag_types SET deleted_at=now(),active=false WHERE id=$1`
	blocked := "Tipe label tidak dapat dihapus karena masih memiliki %d label"
	args := []any{id}
	if parent != "" {
		lock = `SELECT id::text FROM tags WHERE id=$1 AND id_tag_type=$2 AND deleted_at IS NULL FOR UPDATE`
		args = append(args, parent)
		count = `SELECT count(*) FROM transaction_tags WHERE id_tag=$1`
		remove = `UPDATE tags SET deleted_at=now(),active=false WHERE id=$1`
		blocked = "Label tidak dapat dihapus karena digunakan oleh %d transaksi"
	}
	var locked string
	if err := tx.QueryRow(ctx, lock, args...).Scan(&locked); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, count, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		*message = fmt.Sprintf(blocked, n)
		return nil
	}
	_, err := tx.Exec(ctx, remove, id)
	return err
}

func (s *Server) loadTagForm(w http.ResponseWriter, r *http.Request, d obj, parent, id string) bool {
	ctx := r.Context()

	d["Item"] = obj{"active": true}
	if id != "" {
		q := `SELECT code,name,description,active FROM tag_types WHERE id=$1 AND deleted_at IS NULL`
		args := []any{id}
		if parent != "" {
			q = `SELECT code,name,description,active FROM tags WHERE id=$1 AND id_tag_type=$2 AND deleted_at IS NULL`
			args = append(args, parent)
		}
		rows, err := list(ctx, s.db, q, args...)
		if err != nil || len(rows) != 1 {
			s.fail(w, 404)
			return false
		}
		d["Item"] = rows[0]
	}
	return true
}

type tagInput struct {
	code, name, desc string
	active           bool
}

func (item *tagInput) validate(r *http.Request, d obj, label string) bool {
	f := r.PostForm
	code, name, desc := strings.TrimSpace(f.Get("code")), strings.TrimSpace(f.Get("name")), strings.TrimSpace(f.Get("description"))
	active := f.Get("active") == "true"
	d["Item"] = obj{"code": code, "name": name, "description": desc, "active": active}

	if code == "" {
		d["CodeError"] = "Kode " + label + " wajib diisi"
	}
	if name == "" {
		d["NameError"] = "Nama " + label + " wajib diisi"
	}
	if utf8.RuneCountInString(code) > 20 || utf8.RuneCountInString(name) > 100 || utf8.RuneCountInString(desc) > 255 {
		d["Problem"] = "Isian terlalu panjang"
	}
	if d["CodeError"] != nil || d["NameError"] != nil || d["Problem"] != nil {
		return false
	}

	*item = tagInput{code, name, desc, active}
	return true
}
func (s *Server) writeTag(r *http.Request, item tagInput, parent, id, action string, message *string) error {
	ctx := r.Context()
	code, name, desc, active := item.code, item.name, item.desc, item.active
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if parent != "" {
			var locked string
			if e := tx.QueryRow(ctx, "SELECT id::text FROM tag_types WHERE id=$1 AND deleted_at IS NULL FOR SHARE", parent).Scan(&locked); e != nil {
				return e
			}
		}
		if action == "delete" {
			return deleteLabel(r, tx, parent, id, message)
		}
		var result pgconn.CommandTag
		var e error
		switch {
		case parent == "" && id == "":
			result, e = tx.Exec(ctx, `INSERT INTO tag_types(id,code,name,description,active) VALUES(gen_random_uuid(),$1,$2,$3,$4)`, code, name, desc, active)
		case parent == "":
			result, e = tx.Exec(ctx, `UPDATE tag_types SET code=$1,name=$2,description=$3,active=$4,updated_at=now(),row_version=row_version+1 WHERE id=$5 AND deleted_at IS NULL`, code, name, desc, active, id)
		case id == "":
			result, e = tx.Exec(ctx, `INSERT INTO tags(id,code,name,description,active,id_tag_type) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5)`, code, name, desc, active, parent)
		default:
			result, e = tx.Exec(ctx, `UPDATE tags SET code=$1,name=$2,description=$3,active=$4,updated_at=now(),row_version=row_version+1 WHERE id=$5 AND id_tag_type=$6 AND deleted_at IS NULL`, code, name, desc, active, id, parent)
		}
		if e == nil && result.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return e
	})
}
