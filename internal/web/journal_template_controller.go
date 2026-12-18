package web

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

//go:embed templates.js
var templateJS []byte

type templateMeta struct{ Semantic, Keywords, Merchants, Patterns, Min, Max string }

func (m templateMeta) Range() string {
	format := func(v string) string {
		if v == "" {
			return "—"
		}
		n, _ := decimal.NewFromString(v)
		return "Rp " + rupiah(n)
	}
	return format(m.Min) + " - " + format(m.Max)
}

func templateCSV(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func templateResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func templatePreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Formula string
		Amount  json.Number
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || !money.MatchString(in.Amount.String()) {
		w.WriteHeader(400)
		return
	}
	msg := "Formula evaluation failed"
	if err := validateFormula(in.Formula); err != nil {
		msg = err.Error()
		if errors.Is(err, errFormulaSyntax) {
			msg = "Syntax error: " + msg
		}
	} else if result := previewFormula(in.Formula, in.Amount.String()); result != nil {
		n, err := decimal.NewFromString(*result)
		if err == nil {
			templateResponse(w, obj{"valid": true, "result": json.Number(n.String()), "formattedResult": rupiah(n)})
			return
		}
	}
	templateResponse(w, obj{"valid": false, "errors": []string{msg}})
}

func (s *Server) templates(w http.ResponseWriter, r *http.Request, user string, roles []string, api bool) {
	q := r.URL.Query()
	path := strings.TrimPrefix(r.URL.Path, "/templates")
	if api {
		path = strings.TrimPrefix(path, "/api")
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if r.URL.Path == "/transactions/new" {
		id, action = q.Get("templateId"), "transaction"
	}
	method := r.Method
	perm := "TEMPLATE_VIEW"
	switch {
	case api && path == "/formula/preview" && method == "POST":
		if !security.Can(roles, perm) {
			s.fail(w, 403)
			return
		}
		templatePreview(w, r)
		return
	case api && (path == "/recent" || path == "/search") && method == "GET":
		id = ""
	case !api && path == "/new" && method == "GET":
		id, action, perm = "", "new", "TEMPLATE_CREATE"
	case path == "" && method == "POST":
		perm = "TEMPLATE_CREATE"
	case path == "" && method == "GET":
	case !uuid.MatchString(id):
		s.fail(w, 404)
		return
	case action == "" && method == "GET":
	case action == "execute" && ((api && method == "POST") || (!api && method == "GET")),
		action == "transaction" && r.URL.Path == "/transactions/new" && method == "GET":
		perm = "TRANSACTION_CREATE"
	case !api && action == "duplicate" && method == "GET":
		perm = "TEMPLATE_CREATE"
	case !api && action == "toggle-favorite" && method == "POST":
	case !api && method == "POST" && action == "delete", api && method == "DELETE" && action == "":
		perm = "TEMPLATE_DELETE"
		action = "delete"
	case !api && method == "GET" && action == "edit",
		!api && method == "POST" && (action == "" || action == "tags" || strings.HasPrefix(action, "tags/") && strings.HasSuffix(action, "/delete")),
		api && (method == "PUT" && action == "" || method == "POST" && action == "deactivate"):
		perm = "TEMPLATE_EDIT"
	default:
		s.fail(w, 404)
		return
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	if method != "GET" {
		s.templateMutation(w, r, user, id, action, api, roles)
		return
	}
	if action == "execute" {
		redirect(w, r, "/transactions/new?templateId="+id)
		return
	}
	s.templateView(w, r, user, roles, api, path, id, action, nil)
}

func (s *Server) templateView(w http.ResponseWriter, r *http.Request, user string, roles []string, api bool, path, id, action string, retry *templateRetry) {
	q := r.URL.Query()
	d := obj{
		"TemplatePage": true,
		"Action":       action,
		"Create": security.Can(roles,
			"TEMPLATE_CREATE"),
		"Edit": security.Can(roles,
			"TEMPLATE_EDIT"),
		"Delete": security.Can(roles,
			"TEMPLATE_DELETE"),
		"Execute": security.Can(roles,
			"TRANSACTION_CREATE"),
		"Search":     q.Get("search"),
		"Category":   q.Get("category"),
		"Tag":        q.Get("tag"),
		"Categories": strings.Fields("INCOME EXPENSE PAYMENT RECEIPT TRANSFER"),
		"Flows":      strings.Fields("OPERATING FINANCING INVESTING"),
	}
	s.billingFlash(r, "templates/"+id, d)
	ctx := r.Context()
	var output any
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		if !api {
			var fav []string
			if err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT id_journal_template::text FROM user_template_preferences p JOIN users u ON u.id=p.id_user WHERE username=$1 AND is_favorite)`, user).Scan(&fav); err != nil {
				return err
			}
			stars := map[string]bool{}
			for _, k := range fav {
				stars[k] = true
			}
			d["Stars"] = stars
			accounts, e := list(ctx, tx, `SELECT id,account_code||' - '||account_name AS label FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code`)
			if e != nil {
				return e
			}
			labels := map[string]string{}
			for _, a := range accounts {
				labels[a["id"].(string)] = a["label"].(string)
			}
			d["Accounts"], d["Labels"] = accounts, labels
		}
		if id == "" && action == "" {
			f := templateFilter{Category: q.Get("category"), Search: q.Get("search"), Tag: q.Get("tag"), Recent: path == "/recent"}
			if path == "/search" {
				f.Search = q.Get("q")
			}
			items, e := listTemplates(ctx, tx, f)
			if e != nil {
				return e
			}
			if api {
				output = items
				if path == "/search" {
					output = obj{"content": items}
				}
				return nil
			}
			if q.Get("favorites") == "true" {
				filtered := items[:0]
				for _, v := range items {
					if d["Stars"].(map[string]bool)[v.ID] {
						filtered = append(filtered, v)
					}
				}
				items = filtered
			}
			d["Items"] = items
			d["Recent"], err = listTemplates(ctx, tx, templateFilter{Recent: true, Limit: 5})
			if err != nil {
				return err
			}
			d["Tags"], err = templateTags(ctx, tx, "")
			return err
		}
		v := journalTemplate{Category: "EXPENSE", Flow: "OPERATING", Kind: "SIMPLE", Lines: []journalTemplateLine{{Position: "DEBIT", Formula: "amount"}, {Position: "CREDIT", Formula: "amount"}}}
		var m templateMeta
		if id != "" {
			v, err = findTemplate(ctx, tx, id)
			if err != nil {
				return err
			}
			if api {
				output = v
				return nil
			}
			err = tx.QueryRow(ctx, `SELECT coalesce(semantic_description,''),coalesce(array_to_string(keywords,', '),''),coalesce(array_to_string(example_merchants,', '),''),coalesce(array_to_string(merchant_patterns,', '),''),coalesce(trim_scale(typical_amount_min)::text,''),coalesce(trim_scale(typical_amount_max)::text,'') FROM journal_templates WHERE id=$1`, id).Scan(&m.Semantic, &m.Keywords, &m.Merchants, &m.Patterns, &m.Min, &m.Max)
			if err != nil {
				return err
			}
		}
		if action == "duplicate" {
			d["Source"] = v.Name
			v.ID = ""
		}
		if retry != nil {
			v, m, d["Problem"] = retry.v, retry.m, retry.msg
		}
		d["Item"], d["Meta"] = v, m
		d["Keywords"], d["Merchants"], d["Patterns"] = templateCSV(m.Keywords), templateCSV(m.Merchants), templateCSV(m.Patterns)
		debit := 0
		for _, l := range v.Lines {
			if l.Position == "DEBIT" {
				debit++
			}
		}
		d["Debit"], d["Credit"] = debit, len(v.Lines)-debit
		d["CategoryLabel"] = map[string]string{"INCOME": "Pendapatan", "EXPENSE": "Beban", "TRANSFER": "Transfer", "RECEIPT": "Penerimaan", "PAYMENT": "Pembayaran"}[v.Category]
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, 404)
		return
	}
	if err != nil {
		s.fail(w, 500)
		return
	}
	if api {
		templateResponse(w, output)
		return
	}
	if id == "" && action == "" && r.Header.Get("HX-Request") == "true" {
		d["CSRF"] = cookie(r, "csrf")
		_ = view.ExecuteTemplate(w, "templateGrid", d)
		return
	}
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'; connect-src 'self'")
	title := map[string]string{"new": "Template Baru", "edit": "Edit Template", "duplicate": "Duplikat Template", "transaction": "Transaksi Baru", "": "Template Jurnal"}[action]
	s.accountPage(w, r, title, d, 200)
}

type templateRetry struct {
	v   journalTemplate
	m   templateMeta
	msg string
}

func (s *Server) templateMutation(w http.ResponseWriter, r *http.Request, user, id, action string, api bool, roles []string) {
	ctx := r.Context()
	get := r.PostForm.Get
	var v journalTemplate
	var m templateMeta
	var output any
	msg := ""
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		switch action {
		case "toggle-favorite":
			_, e := tx.Exec(ctx, `INSERT INTO user_template_preferences(id,id_user,id_journal_template,is_favorite) SELECT gen_random_uuid(),id,$1,true FROM users WHERE username=$2 ON CONFLICT(id_user,id_journal_template) DO UPDATE SET is_favorite=NOT user_template_preferences.is_favorite,updated_at=now()`, id, user)
			return e
		case "delete":
			msg = "Template berhasil dihapus"
			return deleteTemplate(ctx, tx, id)
		case "deactivate":
			return setTemplateActive(ctx, tx, id, false)
		case "execute":
			var in posting
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				return invalid
			}
			in.TemplateID = id
			in.Category = ""
			transaction, e := createJournal(ctx, tx, in, user, "", false)
			output = obj{"transactionId": transaction}
			return e
		case "tags":
			return changeTemplateTag(ctx, tx, id, get("tag"), true)
		case "":
			if api {
				if json.NewDecoder(r.Body).Decode(&v) != nil {
					return invalid
				}
			} else {
				v = journalTemplate{ID: id, Name: get("templateName"), Category: get("category"), Flow: get("cashFlowCategory"), Kind: get("templateType"), Description: get("description")}
				for i := range r.PostForm["formula"] {
					field := func(k string) string {
						if i < len(r.PostForm[k]) {
							return r.PostForm[k][i]
						}
						return ""
					}
					v.Lines = append(v.Lines, journalTemplateLine{field("accountId"), field("accountHint"), field("position"), field("formula"), field("lineDescription")})
				}
				m = templateMeta{get("semanticDescription"), get("keywordsText"), get("exampleMerchantsText"), get("merchantPatternsText"), get("typicalAmountMin"), get("typicalAmountMax")}
			}
			if strings.TrimSpace(v.Name) == "" {
				return errors.New("Nama template wajib diisi")
			}
			saved, e := saveTemplate(ctx, tx, id, v)
			if e != nil {
				return e
			}
			if !api {
				_, e = tx.Exec(ctx, `UPDATE journal_templates SET semantic_description=nullif($2,''),keywords=$3,example_merchants=$4,merchant_patterns=$5,typical_amount_min=nullif($6,'')::numeric,typical_amount_max=nullif($7,'')::numeric WHERE id=$1`, saved.ID, m.Semantic, templateCSV(m.Keywords), templateCSV(m.Merchants), templateCSV(m.Patterns), m.Min, m.Max)
				if e != nil {
					return e
				}
			}
			output = saved
			msg = "Template berhasil dibuat"
			if id != "" {
				msg = fmt.Sprintf("Template berhasil diperbarui (versi %d)", saved.Version)
			}
			return nil
		default:
			return changeTemplateTag(ctx, tx, id, strings.TrimSuffix(strings.TrimPrefix(action, "tags/"), "/delete"), false)
		}
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if api {
			s.fail(w, 409)
			return
		}
		problem := err.Error()
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) {
			problem = "Data template tidak valid atau sudah ada"
			if action == "delete" && dbErr.Code == "23503" {
				problem = "Template tidak dapat dihapus karena sudah digunakan oleh data lain"
			}
		}
		if action == "" {
			action = "new"
			if id != "" {
				action = "edit"
			}
			s.templateView(w, r, user, roles, false, "", id, action, &templateRetry{v, m, problem})
			return
		}
		s.billingRedirect(w, r, "templates", id, problem, "")
		return
	}
	if api {
		templateResponse(w, output)
		return
	}
	if action == "" {
		id = output.(journalTemplate).ID
	}
	if action == "delete" || action == "toggle-favorite" && get("grid") != "" {
		id = ""
	}
	s.billingRedirect(w, r, "templates", id, "", msg)
}
