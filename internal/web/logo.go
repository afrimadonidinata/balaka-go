package web

import (
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"regexp"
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
	if s.cfg.UploadDir == "" {
		s.fail(w, 404)
		return
	}
	root, err := os.OpenRoot(s.cfg.UploadDir)
	if err != nil {
		s.fail(w, 500)
		return
	}
	defer root.Close()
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
		file, err := root.Open(old)
		if err != nil {
			s.fail(w, 404)
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, security.MaxLogo+64))
		if err != nil {
			s.fail(w, 500)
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
		if e = root.WriteFile(name, ciphertext, 0600); e != nil {
			s.fail(w, 500)
			return
		}
	}
	tag, err := s.db.Exec(r.Context(), "UPDATE company_config SET company_logo_path=nullif($1,''),row_version=row_version+1 WHERE id=$2 AND row_version=$3", name, id, version)
	if err != nil || tag.RowsAffected() != 1 {
		if name != "" && err == nil {
			_ = root.Remove(name)
		}
		s.fail(w, 409)
		return
	}
	if logoName.MatchString(old) {
		_ = root.Remove(old)
	}
	redirect(w, r, "/settings")
}
