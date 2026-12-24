package web

import (
	"crypto/rand"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

const logoPath = "/settings/company/logo"

var logoName = regexp.MustCompile("^logo-[A-Z2-7]{26}[.]enc$")

func (s *Server) logo(w http.ResponseWriter, r *http.Request, roles []string) {
	if r.Method == "POST" && !security.Can(roles, "SETTINGS_EDIT") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	if s.cfg.Store == nil {
		s.fail(w, 404)
		return
	}
	var id, old string
	var version int64
	if s.db.QueryRow(r.Context(), "SELECT id::text,coalesce(company_logo_path,''),row_version FROM company_config LIMIT 1").Scan(&id, &old, &version) != nil {
		s.fail(w, 404)
		return
	}
	if r.Method == "GET" {
		if !logoName.MatchString(old) {
			s.fail(w, 404)
			return
		}
		raw, err := s.cfg.Store.Read(ctx, old)
		if err != nil {
			s.storageError(w, err)
			return
		}
		data, err := security.DecryptFile(s.cfg.Key, raw)
		mime := http.DetectContentType(data)
		if err != nil || !security.ValidLogo(data, mime) {
			s.fail(w, 500)
			return
		}
		w.Header().Set("Content-Type", mime)
		filename := "logo.png"
		if mime == "image/jpeg" {
			filename = "logo.jpg"
		}
		w.Header().Set("Content-Disposition", security.Inline(filename))
		_, _ = w.Write(data)
		return
	}
	async := r.Header.Get("Accept") == "application/json"
	if async && r.PostForm.Get("version") != strconv.FormatInt(version, 10) {
		s.fail(w, 409)
		return
	}
	name := ""
	if !strings.HasSuffix(r.URL.Path, "/delete") {
		f, h, e := r.FormFile("logo")
		if e == http.ErrMissingFile {
			f, h, e = r.FormFile("logoFile")
		}
		if e != nil {
			s.fail(w, 400)
			return
		}
		defer f.Close()
		data, e := io.ReadAll(io.LimitReader(f, security.MaxLogo+1))
		if e != nil || !security.ValidLogo(data, h.Header.Get("Content-Type")) {
			s.fail(w, 400)
			return
		}
		ciphertext, e := security.EncryptFile(s.cfg.Key, data)
		if e != nil {
			s.fail(w, 500)
			return
		}
		name = "logo-" + rand.Text() + ".enc"
		if e = s.cfg.Store.Create(ctx, name, ciphertext); e != nil {
			s.fail(w, 500)
			return
		}
	}
	tag, err := s.db.Exec(r.Context(), "UPDATE company_config SET company_logo_path=nullif($1,''),row_version=row_version+1 WHERE id=$2 AND row_version=$3", name, id, version)
	if err != nil || tag.RowsAffected() != 1 {
		if name != "" && definiteRollback(err) {
			s.removeUpload(ctx, name)
		}
		s.fail(w, 409)
		return
	}
	if logoName.MatchString(old) {
		s.removeUpload(ctx, old)
	}
	if async {
		respond(w, 200, obj{"version": strconv.FormatInt(version+1, 10), "hasLogo": name != ""})
		return
	}
	redirect(w, r, "/settings")
}
