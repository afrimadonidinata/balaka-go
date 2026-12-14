package web

import (
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"net/http"
	"strings"
)

const subjects = "/settings/data-subjects"

func (s *Server) privacy(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	if !security.Can(roles, "DATA_SUBJECT_VIEW") {
		s.fail(w, 403)
		return
	}
	d := obj{}
	if r.URL.Path == subjects && r.Method == "GET" {
		var rows []obj
		q := strings.TrimSpace(r.URL.Query().Get("search"))
		if s.db.QueryRow(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (SELECT id,name,employee_id FROM employees WHERE strpos(lower(name||' '||employee_id),lower($1))>0 ORDER BY name LIMIT 100)t`, q).Scan(&rows) != nil {
			s.fail(w, 500)
			return
		}
		d["Rows"] = rows
		d["Search"] = q
		s.accountPage(w, r, "privacy", d, 200)
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, subjects+"/"), "/")
	if action != "" && action != "anonymize" && action != "export" || r.Method == "POST" && action != "anonymize" {
		s.fail(w, 404)
		return
	}
	if action != "" && !security.Can(roles, "DATA_SUBJECT_"+strings.ToUpper(action)) {
		s.fail(w, 403)
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		s.fail(w, 500)
		return
	}
	defer tx.Rollback(ctx)
	var name, stamp string
	var retain bool
	if tx.QueryRow(ctx, `SELECT name,updated_at::text,EXISTS(SELECT FROM payroll_details WHERE id_employee=e.id) AND (resign_date IS NULL OR resign_date+interval '10 years'>=now()) FROM employees e WHERE id::text=$1 FOR UPDATE`, id).Scan(&name, &stamp, &retain) != nil {
		s.fail(w, 404)
		return
	}
	d["ID"] = id
	d["Name"] = name
	d["Stamp"] = stamp
	d["Retain"] = retain
	d["Action"] = action
	anon := strings.HasPrefix(name, "ANONYMIZED-")
	d["Anon"] = anon
	event := ""
	if action == "export" {
		var fields obj
		if tx.QueryRow(ctx, `SELECT row_to_json(t) FROM (SELECT employee_id,name,email,phone,address,hire_date,resign_date,job_title,department,employment_type,employment_status,bank_name,nik_ktp,npwp,bank_account_number,bpjs_kesehatan_number,bpjs_ketenagakerjaan_number,created_at,updated_at,now() AS export_timestamp FROM employees WHERE id=$1)t`, id).Scan(&fields) != nil {
			s.fail(w, 500)
			return
		}
		for _, field := range []string{"nik_ktp", "npwp", "bank_account_number", "bpjs_kesehatan_number", "bpjs_ketenagakerjaan_number"} {
			raw, _ := fields[field].(string)
			masked, e := security.MaskID(s.cfg.Key, raw)
			if e != nil {
				s.fail(w, 500)
				return
			}
			fields[field] = masked
		}
		d["Export"] = fields
		event = "DATA_EXPORT"
	}
	if r.Method == "POST" {
		reason := strings.TrimSpace(r.PostForm.Get("reason"))
		if reason == "" || len(reason) > 500 || r.PostForm.Get("confirm") != "yes" {
			s.fail(w, 400)
			return
		}
		if anon || r.PostForm.Get("stamp") != stamp {
			s.fail(w, 409)
			return
		}
		_, err = tx.Exec(ctx, `UPDATE employees SET name='ANONYMIZED-'||left(id::text,8),email=NULL,phone=NULL,address=NULL,nik_ktp=NULL,npwp=NULL,bank_name=NULL,bank_account_number=NULL,bank_account_name=NULL,bpjs_kesehatan_number=NULL,bpjs_ketenagakerjaan_number=NULL,active=false,notes='Anonymized per request: '||$2,updated_at=now() WHERE id=$1`, id, reason)
		if err != nil {
			s.fail(w, 500)
			return
		}
		event = "USER_DELETE"
	}
	if event != "" {
		_, err = tx.Exec(ctx, `INSERT INTO security_audit_logs(event_type,username,details) VALUES($1,$2,$3)`, event, user, "Data subject request for employee "+id)
		if err != nil {
			s.fail(w, 500)
			return
		}
	}
	if tx.Commit(ctx) != nil {
		s.fail(w, 500)
		return
	}
	if r.Method == "POST" {
		redirect(w, r, subjects+"/"+id)
		return
	}
	s.accountPage(w, r, "privacy", d, 200)
}
