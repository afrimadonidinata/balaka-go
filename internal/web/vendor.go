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

type vendorField struct {
	Key, Label, Kind string
	Max              int
}

var vendorFields = []vendorField{
	{"code", "Kode", "text", 50}, {"name", "Nama", "text", 255}, {"contactPerson", "Kontak", "text", 255},
	{"email", "Email", "email", 255}, {"phone", "Telepon", "tel", 50}, {"paymentTermDays", "Termin Pembayaran", "number", 10},
	{"defaultExpenseAccount", "Akun Beban Default", "select", 0}, {"address", "Alamat", "textarea", 0},
	{"npwp", "NPWP", "text", 20}, {"nitku", "NITKU", "text", 22}, {"bankName", "Bank", "text", 100},
	{"bankAccountNumber", "Nomor Rekening", "text", 50}, {"bankAccountName", "Atas Nama", "text", 255}, {"notes", "Catatan", "textarea", 0},
}

func (s *Server) vendorPage(w http.ResponseWriter, r *http.Request, roles []string, task string, tabs []operation) {
	ctx := r.Context()
	can := func(permission string) bool { return security.Can(roles, permission) }
	data := obj{"VendorPage": true, "Fields": vendorFields, "Tabs": tabs, "Statements": can("REPORT_VIEW"), "Create": can("VENDOR_CREATE"), "Edit": can("VENDOR_EDIT"), "Deactivate": can("VENDOR_DELETE")}
	if r.Method != "GET" && r.Method != "POST" {
		s.fail(w, 405)
		return
	}
	if r.Method == "GET" && (task == "" || task == "search") {
		s.vendorList(w, r, task == "search", data)
		return
	}
	code, action, _ := strings.Cut(task, "/")
	create := task == "new"
	if create {
		code = ""
	}
	perm := "VENDOR_VIEW"
	switch {
	case create:
		perm = "VENDOR_CREATE"
	case action == "edit" && r.Method == "GET", (action == "" || action == "activate") && code != "" && r.Method == "POST":
		perm = "VENDOR_EDIT"
	case action == "deactivate" && r.Method == "POST":
		perm = "VENDOR_DELETE"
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
		tag, err := s.db.Exec(ctx, "UPDATE vendors SET active=$1,updated_at=now() WHERE code=$2 AND active<>$1", active, code)
		if err != nil {
			s.fail(w, 500)
			return
		}
		if tag.RowsAffected() != 1 {
			s.fail(w, 409)
			return
		}
		msg := "Vendor berhasil dinonaktifkan"
		if active {
			msg = "Vendor berhasil diaktifkan"
		}
		s.billingRedirect(w, r, "vendors", code, "", msg)
		return
	}
	title, back, target := "Vendor Baru", "/vendors", "/vendors/new"
	if !create {
		title = "Edit Vendor"
		back = "/vendors/" + url.PathEscape(code)
		target = back
	}
	v := obj{}
	if r.Method == "POST" {
		var problems map[string]string
		v, problems = readVendor(r)
		next := v["code"].(string)
		if account := v["defaultExpenseAccount"].(string); account != "" && !uuid.MatchString(account) {
			problems["defaultExpenseAccount"] = "Akun beban tidak valid"
		}
		if len(problems) == 0 {
			err := s.saveVendor(r, code, v)
			var pg *pgconn.PgError
			switch {
			case err == nil:
				msg := "Vendor berhasil dibuat"
				if !create {
					msg = "Vendor berhasil diperbarui"
				}
				s.billingRedirect(w, r, "vendors", next, "", msg)
				return
			case errors.As(err, &pg) && pg.Code == "23505":
				problems["code"] = "Kode vendor sudah digunakan: " + next
			case errors.Is(err, invalid):
				problems["defaultExpenseAccount"] = "Akun beban tidak valid"
			default:
				s.fail(w, 500)
				return
			}
		}
		data["Problems"] = problems
	} else if !create {
		rows, err := list(ctx, s.db, `SELECT v.code,v.name,v.contact_person "contactPerson",v.email,v.phone,v.payment_term_days::text "paymentTermDays",v.address,v.npwp,v.nitku,v.bank_name "bankName",v.bank_account_number "bankAccountNumber",v.bank_account_name "bankAccountName",v.notes,v.active,
 v.id_default_expense_account "defaultExpenseAccount",a.account_code||' - '||a.account_name expense
 FROM vendors v LEFT JOIN chart_of_accounts a ON a.id=v.id_default_expense_account WHERE v.code=$1`, code)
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
		if action == "" {
			s.billingFlash(r, "vendors/"+code, data)
			data["Detail"], data["V"] = true, v
			w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
			s.accountPage(w, r, "Detail Vendor", data, 200)
			return
		}
	}
	accounts, err := list(ctx, s.db, strings.Replace(choices["billExpense"], " · ", " - ", 1))
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["V"], data["Back"], data["Target"], data["Accounts"] = v, back, target, accounts
	s.accountPage(w, r, title, data, 200)
}

func readVendor(r *http.Request) (obj, map[string]string) {
	v := obj{}
	problems := map[string]string{}
	for _, field := range vendorFields {
		val := strings.TrimSpace(r.PostForm.Get(field.Key))
		if field.Max > 0 && utf8.RuneCountInString(val) > field.Max {
			problems[field.Key] = field.Label + " terlalu panjang"
		}
		v[field.Key] = val
	}
	next := v["code"].(string)
	if next == "" {
		problems["code"] = "Kode vendor wajib diisi"
	} else if !invoiceCode.MatchString(next) || next == "new" || next == "search" {
		problems["code"] = "Kode vendor tidak valid"
	}
	if v["name"] == "" {
		problems["name"] = "Nama vendor wajib diisi"
	}
	if email := v["email"].(string); email != "" {
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			problems["email"] = "Format email tidak valid"
		}
	}
	if days := v["paymentTermDays"].(string); days != "" {
		if n, err := strconv.ParseInt(days, 10, 32); err != nil || n < 0 {
			problems["paymentTermDays"] = "Termin pembayaran tidak valid"
		}
	}
	return v, problems
}

func (s *Server) saveVendor(r *http.Request, original string, v obj) error {
	npwp := v["npwp"].(string)
	if npwp != "" {
		var err error
		npwp, err = security.Seal(s.cfg.Key, npwp)
		if err != nil {
			return err
		}
	}
	args := pgx.NamedArgs{}
	for key, val := range v {
		args[key] = val
	}
	args["npwp"] = npwp
	const columns = `(code,name,contact_person,email,phone,payment_term_days,address,npwp,nitku,bank_name,bank_account_number,bank_account_name,notes,id_default_expense_account)`
	const values = `@code,@name,nullif(@contactPerson,''),nullif(@email,''),nullif(@phone,''),nullif(@paymentTermDays,'')::int,nullif(@address,''),
 nullif(@npwp,''),nullif(@nitku,''),nullif(@bankName,''),nullif(@bankAccountNumber,''),nullif(@bankAccountName,''),nullif(@notes,''),nullif(@defaultExpenseAccount,'')::uuid`
	const valid = `(@defaultExpenseAccount='' OR EXISTS(SELECT FROM chart_of_accounts WHERE id::text=@defaultExpenseAccount AND active AND NOT is_header AND account_type='EXPENSE' AND deleted_at IS NULL))`
	sql := "INSERT INTO vendors " + columns + " SELECT " + values + " WHERE " + valid
	if original != "" {
		args["original"] = original
		sql = "UPDATE vendors SET " + columns + "=(" + values + "),updated_at=now() WHERE code=@original AND " + valid
	}
	tag, err := s.db.Exec(r.Context(), sql, args)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return invalid
	}
	return nil
}

func (s *Server) vendorList(w http.ResponseWriter, r *http.Request, picker bool, data obj) {
	q := r.URL.Query()
	search, active := q.Get("search"), q.Get("active")
	const filter = ` FROM vendors WHERE ($1='' OR active::text=$1) AND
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
	rows, err := list(r.Context(), s.db, "SELECT code,name,contact_person,phone,active"+filter+" LIMIT 21 OFFSET $3", active, search, page*20)
	if err != nil {
		s.fail(w, 500)
		return
	}
	link := func(n int) string {
		return "/vendors?" + url.Values{"search": {search}, "active": {active}, "page": {strconv.Itoa(n)}}.Encode()
	}
	if page > 0 {
		data["Prev"] = link(page - 1)
	}
	if len(rows) > 20 {
		data["Next"] = link(page + 1)
		rows = rows[:20]
	}
	data["List"], data["Rows"], data["Search"], data["Active"] = true, rows, search, active
	s.accountPage(w, r, "Daftar Vendor", data, 200)
}
