package web

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

//go:embed projects.js
var projectJS string

func validProjectCode(code string) bool {
	return code != "" && code != "new" && code != "." && code != ".." && !strings.ContainsAny(code, "/\\?#") && utf8.RuneCountInString(code) <= 50
}

func (s *Server) projectClients(ctx context.Context, d obj, selected string) error {
	clients, err := list(ctx, s.db, "SELECT id,code,name FROM clients WHERE active OR id::text=$1 ORDER BY code", selected)
	if err != nil {
		return err
	}
	d["Clients"], d["ClientID"] = clients, selected
	for _, c := range clients {
		if c["id"] == selected {
			d["ClientLabel"] = c["code"].(string) + " - " + c["name"].(string)
		}
	}
	return nil
}

func (s *Server) projectList(w http.ResponseWriter, r *http.Request, d obj) {
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'; connect-src 'self'")
	q := r.URL.Query()
	client, status, search := q.Get("clientId"), q.Get("status"), strings.TrimSpace(q.Get("search"))
	if client != "" && !uuid.MatchString(client) {
		s.fail(w, 400)
		return
	}
	if err := s.projectClients(r.Context(), d, client); err != nil {
		s.fail(w, 500)
		return
	}
	rows, err := list(r.Context(), s.db, `SELECT p.id,p.code,p.name,p.status,p.contract_value::text amount,c.name client,
 (SELECT string_agg(m.name||' '||m.status||' '||m.weight_percent||'%',', ' ORDER BY m.sequence)
 FROM project_milestones m WHERE m.id_project=p.id) milestones
 FROM (SELECT *`+projectWhere+`) p LEFT JOIN clients c ON c.id=p.id_client ORDER BY p.code`, status, client, search)
	if err != nil {
		s.fail(w, 500)
		return
	}
	for _, p := range rows {
		p["Status"] = projectStatusLabel(p["status"].(string))
		if v, ok := p["amount"].(string); ok {
			p["Amount"] = numbers(r.Context()).amount(dec(v))
		}
	}
	d["ProjectList"], d["Rows"], d["Search"], d["Filter"] = true, rows, search, status
	s.accountPage(w, r, "operations", d, 200)
}

func (s *Server) projectPage(w http.ResponseWriter, r *http.Request, roles []string, task string) {
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
	ctx := r.Context()
	code, action, _ := strings.Cut(task, "/")
	create := task == "new"
	edit := security.Can(roles, "PROJECT_EDIT")
	termRoute, isTerm := strings.CutPrefix(action, "payment-terms/")
	allowed := edit
	if isTerm && strings.HasSuffix(termRoute, "/generate-invoice") {
		allowed = security.Can(roles, "INVOICE_CREATE")
	}
	if create && !security.Can(roles, "PROJECT_CREATE") || !create && (action != "" || r.Method == "POST") && !allowed {
		s.fail(w, 403)
		return
	}
	p := obj{}
	id := ""
	if !create {
		var err error
		p, err = findProject(ctx, s.db, projectKey{code: code})
		if errors.Is(err, errProjectMissing) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		id = p["id"].(string)
	}
	if isTerm {
		s.paymentTermPage(w, r, p, termRoute)
		return
	}
	if route, ok := strings.CutPrefix(action, "milestones/"); ok {
		s.milestonePage(w, r, p, route)
		return
	}
	if create || r.Method == "GET" && action == "edit" || r.Method == "POST" && action == "" {
		s.projectEditor(w, r, p, id, code)
		return
	}
	if r.Method == "POST" {
		status, message := "", ""
		switch action {
		case "complete":
			status, message = "COMPLETED", "Proyek berhasil diselesaikan"
		case "archive":
			status, message = "ARCHIVED", "Proyek berhasil diarsipkan"
		case "reactivate":
			status, message = "ACTIVE", "Proyek berhasil diaktifkan kembali"
		default:
			s.fail(w, 404)
			return
		}
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			var current string
			if err := tx.QueryRow(ctx, "SELECT status FROM projects WHERE id=$1 FOR UPDATE", id).Scan(&current); err != nil {
				return err
			}
			// Completion and archival require an active project. Only inactive projects can be reactivated.
			if (action == "reactivate" && current == "ACTIVE") || (action != "reactivate" && current != "ACTIVE") {
				return conflict
			}
			return setProjectStatus(ctx, tx, id, status)
		})
		if err != nil {
			s.fail(w, 409)
			return
		}
		s.billingRedirect(w, r, "projects", code, "", message)
		return
	}
	if action != "" {
		s.fail(w, 404)
		return
	}
	d := obj{"ProjectDetail": p, "Edit": edit, "ViewClient": security.Can(roles, "CLIENT_VIEW")}
	if client, ok := p["id_client"].(string); ok {
		c, err := findClient(ctx, s.db, clientKey{id: client})
		if err != nil {
			s.fail(w, 500)
			return
		}
		p["client_code"], p["client_name"] = c["code"], c["name"]
	}
	p["Status"] = projectStatusLabel(p["status"].(string))
	for _, k := range []string{"contract_value", "budget_amount"} {
		if v, ok := p[k].(string); ok {
			p[k] = numbers(r.Context()).money(dec(v))
		}
	}
	for _, k := range []string{"start_date", "end_date"} {
		if v, ok := p[k].(string); ok {
			p[k] = projectDate(v)
		}
	}
	if err := s.milestoneSection(ctx, d, id, edit && p["status"] == "ACTIVE"); err != nil {
		s.fail(w, 500)
		return
	}
	if err := s.paymentTermSection(ctx, d, id, p["status"] == "ACTIVE" && security.Can(roles, "INVOICE_CREATE")); err != nil {
		s.fail(w, 500)
		return
	}
	s.billingFlash(r, "projects/"+code, d)
	s.accountPage(w, r, "Detail Proyek", d, 200)
}

func (s *Server) projectEditor(w http.ResponseWriter, r *http.Request, p obj, id, code string) {
	title, cancel, msg := "Edit Proyek", "/projects/"+code, "Proyek berhasil diperbarui"
	if id == "" {
		title, cancel, msg = "Proyek Baru", "/projects", "Proyek berhasil ditambahkan"
	}
	d := obj{"ProjectForm": true, "Action": "/projects/" + code, "Cancel": cancel}
	ctx := r.Context()
	client, _ := p["id_client"].(string)
	if r.Method == "POST" {
		field := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
		client = field("clientId")
		p = obj{"code": field("code"), "name": field("name"), "description": field("description")}
		if client != "" {
			p["id_client"] = client
		}
		for k, key := range map[string]string{"contractValue": "contract_value", "budgetAmount": "budget_amount", "startDate": "start_date", "endDate": "end_date"} {
			if v := field(k); v != "" {
				p[key] = v
				if strings.HasSuffix(k, "Date") {
					if _, err := time.Parse(time.DateOnly, v); err != nil {
						d["Error"] = "Tanggal tidak valid"
					}
				} else if !money.MatchString(v) {
					d["Error"] = "Nilai tidak valid"
				}
			}
		}
	}
	if err := s.projectClients(ctx, d, client); err != nil {
		s.fail(w, 500)
		return
	}
	if r.Method == "POST" {
		next, name := p["code"].(string), p["name"].(string)
		if !validProjectCode(next) {
			d["CodeError"] = "Kode proyek tidak valid"
		}
		if name == "" {
			d["NameError"] = "Nama proyek wajib diisi"
		} else if utf8.RuneCountInString(name) > 255 {
			d["NameError"] = "Nama proyek terlalu panjang"
		}
		if client != "" && d["ClientLabel"] == nil {
			d["Error"] = "Klien tidak ditemukan"
		}
		if d["CodeError"] == nil && d["NameError"] == nil && d["Error"] == nil {
			err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				_, err := saveProject(ctx, tx, id, p)
				return err
			})
			if errors.Is(err, errProjectCodeTaken) {
				d["CodeError"] = "Project code already exists: " + next
			} else if err != nil {
				s.fail(w, 500)
				return
			} else {
				s.billingRedirect(w, r, "projects", next, "", msg)
				return
			}
		}
	}
	d["V"] = p
	s.accountPage(w, r, title, d, 200)
}
