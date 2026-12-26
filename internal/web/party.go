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

type partyGroup struct {
	Title  string
	Fields []partyField
}

func (s *Server) partyPage(w http.ResponseWriter, r *http.Request, roles []string, task string, client bool) {
	ctx := r.Context()
	can := func(permission string) bool { return security.Can(roles, permission) }
	path, label, prefix := "vendors", "Vendor", "VENDOR_"
	deactivate := "VENDOR_DELETE"
	groups := vendorGroups
	var fields []partyField
	created, duplicate := "Vendor berhasil dibuat", "Kode vendor sudah digunakan: "
	if client {
		path, label, prefix = "clients", "Klien", "CLIENT_"
		deactivate, groups = "CLIENT_EDIT", clientGroups
		created, duplicate = "Klien berhasil ditambahkan", "Client code already exists: "
	}
	for _, group := range groups {
		fields = append(fields, group.Fields...)
	}
	data := obj{"VendorPage": !client, "ClientPage": client, "Groups": groups, "Statements": can("REPORT_VIEW"), "Create": can(prefix + "CREATE"), "Edit": can(prefix + "EDIT"), "Deactivate": can(deactivate)}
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
		if client {
			err := setClientActive(ctx, s.db, clientKey{code: code}, active)
			if errors.Is(err, pgx.ErrNoRows) {
				s.fail(w, 409)
				return
			}
			if err != nil {
				s.fail(w, 500)
				return
			}
		} else {
			tag, err := s.db.Exec(ctx, "UPDATE vendors SET active=$1,updated_at=now() WHERE code=$2 AND active<>$1", active, code)
			if err != nil {
				s.fail(w, 500)
				return
			}
			if tag.RowsAffected() != 1 {
				s.fail(w, 409)
				return
			}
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
				_, err = saveClient(ctx, s.db, clientKey{code: code}, v)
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
			case errors.Is(err, duplicateClient), errors.As(err, &pg) && pg.Code == "23505":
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
		if client {
			var err error
			v, err = findClient(ctx, s.db, clientKey{code: code})
			if errors.Is(err, pgx.ErrNoRows) {
				s.fail(w, 404)
				return
			}
			if err != nil {
				s.fail(w, 500)
				return
			}
		} else {
			rows, err := list(ctx, s.db, vendorByCode, code)
			if err != nil {
				s.fail(w, 500)
				return
			}
			if len(rows) == 0 {
				s.fail(w, 404)
				return
			}
			v = rows[0]
			if raw, _ := v["npwp"].(string); strings.HasPrefix(raw, "ENC:") {
				v["npwp"], err = security.Open(s.cfg.Key, raw)
				if err != nil {
					s.fail(w, 500)
					return
				}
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
	path, title := "vendors", "Daftar Vendor"
	if client {
		path, title = "clients", "Daftar Klien"
	}
	filter := " FROM " + path + partyFilter + " ORDER BY name,code"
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
	data["PageNumber"] = page + 1
	var rows []obj
	var more bool
	var err error
	if client {
		var total int
		rows, total, err = clientPage(r.Context(), s.db, active, search, page*20, 20)
		data["Matches"] = total
		more = total > (page+1)*20
	} else {
		rows, err = list(r.Context(), s.db, "SELECT code,name,contact_person,phone,active,count(*) OVER() AS matches"+filter+" LIMIT 21 OFFSET $3", active, search, page*20)
		if len(rows) > 0 {
			data["Matches"] = rows[0]["matches"]
		}
		more = len(rows) > 20
		if more {
			rows = rows[:20]
		}
	}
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
	if more {
		data["Next"] = link(page + 1)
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
