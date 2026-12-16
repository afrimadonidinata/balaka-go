package web

import (
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type partyField struct {
	Key, Label, Kind string
	Max              int
}

func (s *Server) partyPage(w http.ResponseWriter, r *http.Request, roles []string, task string, tabs []operation, client bool) {
	ctx := r.Context()
	can := func(permission string) bool { return security.Can(roles, permission) }
	path, label, prefix := "vendors", "Vendor", "VENDOR_"
	deactivate, fields := "VENDOR_DELETE", vendorFields
	created, duplicate := "Vendor berhasil dibuat", "Kode vendor sudah digunakan: "
	if client {
		path, label, prefix = "clients", "Klien", "CLIENT_"
		deactivate, fields = "CLIENT_EDIT", clientFields
		created, duplicate = "Klien berhasil ditambahkan", "Client code already exists: "
	}
	data := obj{"VendorPage": !client, "ClientPage": client, "Fields": fields, "Tabs": tabs, "Statements": can("REPORT_VIEW"), "Create": can(prefix + "CREATE"), "Edit": can(prefix + "EDIT"), "Deactivate": can(deactivate)}
	if r.Method != "GET" && r.Method != "POST" {
		s.fail(w, 405)
		return
	}
	if r.Method == "GET" && (task == "" || task == "search") {
		s.partyList(w, r, task == "search", data, client)
		return
	}
	code, action, _ := strings.Cut(task, "/")
	create := task == "new"
	if create {
		code = ""
	}
	perm := prefix + "VIEW"
	switch {
	case create:
		perm = prefix + "CREATE"
	case action == "edit" && r.Method == "GET", (action == "" || action == "activate") && code != "" && r.Method == "POST":
		perm = prefix + "EDIT"
	case action == "deactivate" && r.Method == "POST":
		perm = deactivate
	case action == "" && code != "" && r.Method == "GET":
	default:
		s.fail(w, 404)
		return
	}
	if !can(perm) {
		s.fail(w, 403)
		return
	}
	if r.Method == "POST" && (action == "deactivate" || action == "activate") {
		active := action == "activate"
		tag, err := s.db.Exec(ctx, "UPDATE "+path+" SET active=$1,updated_at=now() WHERE code=$2 AND active<>$1", active, code)
		if err != nil {
			s.fail(w, 500)
			return
		}
		if tag.RowsAffected() != 1 {
			s.fail(w, 409)
			return
		}
		msg := label + " berhasil dinonaktifkan"
		if active {
			msg = label + " berhasil diaktifkan"
		}
		s.billingRedirect(w, r, path, code, "", msg)
		return
	}
	title, back, target := label+" Baru", "/"+path, "/"+path+"/new"
	if !create {
		title = "Edit " + label
		back = "/" + path + "/" + url.PathEscape(code)
		target = back
	}
	v := obj{"idType": "TIN"}
	if r.Method == "POST" {
		var problems map[string]string
		v, problems = readParty(r, fields, strings.ToLower(label))
		if client {
			validateClient(v, problems)
		}
		next := v["code"].(string)
		if account, _ := v["defaultExpenseAccount"].(string); account != "" && !uuid.MatchString(account) {
			problems["defaultExpenseAccount"] = "Akun beban tidak valid"
		}
		if len(problems) == 0 {
			var err error
			if client {
				err = s.saveClient(r, code, v)
			} else {
				err = s.saveVendor(r, code, v)
			}
			var pg *pgconn.PgError
			switch {
			case err == nil:
				msg := created
				if !create {
					msg = label + " berhasil diperbarui"
				}
				s.billingRedirect(w, r, path, next, "", msg)
				return
			case errors.As(err, &pg) && pg.Code == "23505":
				problems["code"] = duplicate + next
			case errors.Is(err, pgx.ErrNoRows):
				s.fail(w, 404)
				return
			case errors.Is(err, invalid):
				problems["defaultExpenseAccount"] = "Akun beban tidak valid"
			default:
				s.fail(w, 500)
				return
			}
		}
		data["Problems"] = problems
	} else if !create {
		query := vendorByCode
		if client {
			query = clientByCode
		}
		rows, err := list(ctx, s.db, query, code)
		if err != nil {
			s.fail(w, 500)
			return
		}
		if len(rows) == 0 {
			s.fail(w, 404)
			return
		}
		v = rows[0]
		if raw, _ := v["npwp"].(string); !client && strings.HasPrefix(raw, "ENC:") {
			v["npwp"], err = security.Open(s.cfg.Key, raw)
			if err != nil {
				s.fail(w, 500)
				return
			}
		}
		if action == "" {
			if client && s.clientHistory(ctx, data, v, roles) != nil {
				s.fail(w, 500)
				return
			}
			s.billingFlash(r, path+"/"+code, data)
			data["Detail"], data["V"] = true, v
			w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
			s.accountPage(w, r, "Detail "+label, data, 200)
			return
		}
	}
	data["V"], data["Back"], data["Target"] = v, back, target
	if client {
		s.accountPage(w, r, title, data, 200)
		return
	}
	accounts, err := list(ctx, s.db, strings.Replace(choices["billExpense"], " · ", " - ", 1))
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["Accounts"] = accounts
	s.accountPage(w, r, title, data, 200)
}

func readParty(r *http.Request, fields []partyField, label string) (obj, map[string]string) {
	v := obj{}
	problems := map[string]string{}
	for _, field := range fields {
		val := strings.TrimSpace(r.PostForm.Get(field.Key))
		if field.Max > 0 && utf8.RuneCountInString(val) > field.Max {
			problems[field.Key] = field.Label + " terlalu panjang"
		}
		v[field.Key] = val
	}
	next := v["code"].(string)
	if next == "" {
		problems["code"] = "Kode " + label + " wajib diisi"
	} else if !invoiceCode.MatchString(next) || next == "new" || next == "search" {
		problems["code"] = "Kode " + label + " tidak valid"
	}
	if v["name"] == "" {
		problems["name"] = "Nama " + label + " wajib diisi"
	}
	if email := v["email"].(string); email != "" {
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			problems["email"] = "Format email tidak valid"
		}
	}
	if days, _ := v["paymentTermDays"].(string); days != "" {
		if n, err := strconv.ParseInt(days, 10, 32); err != nil || n < 0 {
			problems["paymentTermDays"] = "Termin pembayaran tidak valid"
		}
	}
	return v, problems
}

func (s *Server) partyList(w http.ResponseWriter, r *http.Request, picker bool, data obj, client bool) {
	q := r.URL.Query()
	search, active := q.Get("search"), q.Get("active")
	path, title, column := "vendors", "Daftar Vendor", "phone"
	if client {
		path, title, column = "clients", "Daftar Klien", "email"
	}
	filter := " FROM " + path + ` WHERE ($1='' OR active::text=$1) AND
 ($2='' OR strpos(lower(code),lower($2))>0 OR strpos(lower(name),lower($2))>0 OR strpos(lower(contact_person),lower($2))>0)
 ORDER BY name,code`
	if picker {
		rows, err := list(r.Context(), s.db, "SELECT id,code,name"+filter+" LIMIT 10", "true", q.Get("q"))
		if err != nil {
			s.fail(w, 500)
			return
		}
		respond(w, 200, rows)
		return
	}
	page := 0
	if q.Has("page") {
		var err error
		page, err = strconv.Atoi(q.Get("page"))
		if err != nil || page < 0 || page > 100000000 {
			s.fail(w, 400)
			return
		}
	}
	rows, err := list(r.Context(), s.db, "SELECT code,name,contact_person,"+column+",active"+filter+" LIMIT 21 OFFSET $3", active, search, page*20)
	if err != nil {
		s.fail(w, 500)
		return
	}
	link := func(n int) string {
		return "/" + path + "?" + url.Values{"search": {search}, "active": {active}, "page": {strconv.Itoa(n)}}.Encode()
	}
	if page > 0 {
		data["Prev"] = link(page - 1)
	}
	if len(rows) > 20 {
		data["Next"] = link(page + 1)
		rows = rows[:20]
	}
	data["List"], data["Rows"], data["Search"], data["Active"] = true, rows, search, active
	if client {
		w.Header().Add("Vary", "HX-Request")
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = view.ExecuteTemplate(w, "clientTable", data)
			return
		}
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'; connect-src 'self'")
	}
	s.accountPage(w, r, title, data, 200)
}
