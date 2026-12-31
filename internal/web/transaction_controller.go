package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

// Session routes share accounting operations with the bearer API.
func (s *Server) transactionPage(w http.ResponseWriter, r *http.Request, user string, roles []string) bool {
	if !strings.HasPrefix(r.URL.Path, "/transactions/") {
		return false
	}
	path := strings.TrimPrefix(r.URL.Path, "/transactions/")
	api := strings.HasPrefix(path, "api/")
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "api/"), "/")
	perm := "TRANSACTION_VIEW"
	switch {
	case path == "quick" && r.Method == "POST":
		perm = "TRANSACTION_CREATE"
	case !api && uuid.MatchString(id) && action == "void":
		perm = "TRANSACTION_VOID"
	case r.Method != "GET":
		return false
	case path == "api" || path == "api/search" || uuid.MatchString(id) && action == "":
	case path == "new" && !r.URL.Query().Has("templateId"), path == "quick/templates", path == "quick/form", path == "templates/search", path == "preview":
		perm = "TRANSACTION_CREATE"
	default:
		return false
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return true
	}
	switch {
	case path == "api" || path == "api/search":
		s.transactionList(w, r, true, roles)
	case path == "quick":
		s.sessionTransactionWrite(w, r, user, "quick", "")
	case action == "void" && r.Method == "POST":
		s.sessionTransactionWrite(w, r, user, "void", id)
	case uuid.MatchString(id):
		s.transactionDetail(w, r, id, api, action == "void", roles)
	default:
		s.transactionTemplates(w, r, path)
	}
	return true
}

func (s *Server) transactionList(w http.ResponseWriter, r *http.Request, api bool, roles []string) {
	ctx, q := r.Context(), r.URL.Query()
	page, size := 0, 20
	var err error
	if q.Has("page") {
		page, err = strconv.Atoi(q.Get("page"))
	}
	if err == nil && q.Has("size") {
		size, err = strconv.Atoi(q.Get("size"))
	}
	if err != nil || page < 0 || page > 2147483647 || size < 1 || size > 200 {
		s.fail(w, 400)
		return
	}
	for _, key := range []string{"startDate", "endDate"} {
		if v := q.Get(key); v != "" {
			if _, e := time.Parse(time.DateOnly, v); e != nil {
				s.fail(w, 400)
				return
			}
		}
	}
	search := q.Get("search")
	if r.URL.Path == "/transactions/api/search" {
		search = q.Get("q")
	}
	if strings.TrimSpace(search) != "" {
		// Java search takes precedence over list filters.
		q = make(url.Values)
	}
	if project := q.Get("projectId"); project != "" && !uuid.MatchString(project) {
		s.fail(w, 400)
		return
	}
	if tag := q.Get("tagId"); tag != "" && !uuid.MatchString(tag) {
		s.fail(w, 400)
		return
	}
	rows, total, err := findTransactions(ctx, s.db, q, search, page, size)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if api {
		respond(w, 200, obj{"content": rows, "totalElements": total, "number": page, "size": size, "totalPages": (total + int64(size) - 1) / int64(size)})
		return
	}
	d := obj{"CanCreate": security.Can(roles, "TRANSACTION_CREATE"), "TransactionUI": true, "Rows": rows, "CSRF": cookie(r, "csrf"), "Query": q, "Search": search, "Total": total, "CanTag": security.Can(roles, "TAG_CREATE") && security.Can(roles, "TRANSACTION_EDIT")}
	link := func(n int) string {
		v := r.URL.Query()
		v.Set("page", strconv.Itoa(n))
		return "/transactions?" + v.Encode()
	}
	if page > 0 {
		d["Prev"] = link(page - 1)
	}
	if (int64(page)+1)*int64(size) < total {
		d["Next"] = link(page + 1)
	}
	if r.Header.Get("HX-Request") == "true" {
		d["Numbers"] = numbers(r.Context())
		_ = view.ExecuteTemplate(w, "transactionTable", d)
		return
	}
	var count int
	if err = s.db.QueryRow(ctx, "SELECT count(*) FROM transactions WHERE status='DRAFT' AND deleted_at IS NULL").Scan(&count); err != nil {
		s.fail(w, 500)
		return
	}
	d["TagGroups"], err = tagGroups(ctx, s.db, "")
	if err != nil {
		s.fail(w, 500)
		return
	}
	d["DraftCount"] = count
	d["Categories"] = []string{"INCOME", "EXPENSE", "PAYMENT", "RECEIPT", "TRANSFER"}
	d["Templates"], err = list(ctx, s.db, "SELECT id,template_name name FROM journal_templates WHERE active AND is_current_version AND deleted_at IS NULL ORDER BY template_name")
	if err != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, "transactions", d, 200)
}

func (s *Server) transactionDetail(w http.ResponseWriter, r *http.Request, id string, api, void bool, roles []string) {
	rows, err := list(r.Context(), s.db, `SELECT t.id,t.description,t.void_reason,t.void_notes,t.amount,t.amount::text exact,t.status,t.transaction_date "transactionDate",t.transaction_number "transactionNumber",t.reference_number "referenceNumber",t.id_journal_template "templateId",
 (SELECT string_agg(original_filename,', ') FROM documents d WHERE d.id_transaction=t.id AND d.deleted_at IS NULL) documents,
 (SELECT coalesce(sum(debit_amount),0)::text FROM journal_entries WHERE id_transaction=t.id AND deleted_at IS NULL) debit,
 (SELECT coalesce(sum(credit_amount),0)::text FROM journal_entries WHERE id_transaction=t.id AND deleted_at IS NULL) credit
 FROM transactions t WHERE t.id=$1 AND t.deleted_at IS NULL`, id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if len(rows) == 0 {
		s.fail(w, 404)
		return
	}
	row := rows[0]
	if api {
		respond(w, 200, row)
		return
	}
	if void && row["status"] != "POSTED" {
		redirect(w, r, "/transactions/"+id)
		return
	}
	row["Tags"], err = list(r.Context(), s.db, `SELECT g.name category,a.name FROM transaction_tags b JOIN tags a ON a.id=b.id_tag JOIN tag_types g ON g.id=a.id_tag_type WHERE b.id_transaction=$1 ORDER BY g.name,a.name`, id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	display, e := s.transactionDisplay(r, id, row)
	if e != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, "Detail Transaksi", obj{"TransactionUI": true, "Transaction": row, "Display": display, "CanPost": security.Can(roles, "TRANSACTION_POST"), "CanDelete": security.Can(roles, "TRANSACTION_DELETE"), "Void": void, "CanVoid": security.Can(roles, "TRANSACTION_VOID"), "CanEdit": security.Can(roles, "TRANSACTION_EDIT"), "Created": r.URL.Query().Get("created") == "true"}, 200)
}

type sessionDraft struct {
	TagIDs []string
	posting
	ReferenceNumber, Notes, ProjectID string
	AccountMappings                   map[string]string
}

func (s *Server) sessionTransactionWrite(w http.ResponseWriter, r *http.Request, user, action, id string) {
	ctx := r.Context()
	form := action == "quick" || action == "void" && !strings.HasPrefix(r.URL.Path, "/transactions/api")
	var result obj
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var e error
		switch action {
		case "quick", "create":
			var in sessionDraft
			if form {
				f := r.PostForm
				in.TransactionDate = f.Get("transactionDate")
				if in.TransactionDate == "" {
					in.TransactionDate = time.Now().Format(time.DateOnly)
				}
				in.TemplateID, in.Amount, in.Description = f.Get("templateId"), json.Number(f.Get("amount")), f.Get("description")
				in.ReferenceNumber, in.Notes, in.ProjectID = f.Get("referenceNumber"), f.Get("notes"), f.Get("projectId")
				in.AccountMappings = map[string]string{}
				for key := range f {
					if uuid.MatchString(key) {
						in.AccountMappings[key] = f.Get(key)
					}
				}
			} else if !decode(r, &in) {
				return invalid
			}
			if e = resolveMappings(ctx, tx, &in.posting, in.AccountMappings); e != nil {
				return e
			}
			if form {
				if e = expand(ctx, tx, &in.posting); e != nil {
					return invalid
				}
			}
			id, e = saveSessionDraft(ctx, tx, in, user)
		case "manual", "manual-post":
			var in posting
			if !decode(r, &in) {
				return invalid
			}
			id, e = createJournal(ctx, tx, in, user, "", true)
			if e == nil && action == "manual-post" {
				e = postJournal(ctx, tx, id, user)
			}
		case "edit":
			e = changeJournal(ctx, tx, id, user, "edit", r)
		case "post":
			e = postJournal(ctx, tx, id, user)
			if errors.Is(e, conflict) {
				e = postingConflict(ctx, tx, id)
			}
		case "void":
			e = changeJournal(ctx, tx, id, user, "void", r)
		}
		if e != nil {
			return e
		}
		result, e = journalView(ctx, tx, id)
		return e
	})
	if err != nil {
		var detail *correctionError
		if errors.As(err, &detail) {
			detail.write(w)
			return
		}
		if errors.Is(err, conflict) {
			problem(w, 409, "conflict")
		} else {
			problem(w, 400, "invalid_transaction")
		}
		return
	}
	if form {
		path := "/transactions/" + id
		redirect(w, r, path)
		return
	}
	result["id"] = id
	respond(w, 200, result)
}

func (s *Server) transactionTemplates(w http.ResponseWriter, r *http.Request, path string) {
	ctx, q := r.Context(), r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	data := obj{"CSRF": cookie(r, "csrf"), "Recent": query == ""}
	var err error
	fragment := "transactionChoices"
	if path == "quick/form" || path == "preview" {
		id := q.Get("templateId")
		if !uuid.MatchString(id) {
			s.fail(w, 400)
			return
		}
		var name string
		if err = s.db.QueryRow(ctx, "SELECT template_name FROM journal_templates WHERE id=$1 AND is_current_version AND active AND deleted_at IS NULL", id).Scan(&name); err != nil {
			s.fail(w, 404)
			return
		}
		data["Name"], data["ID"] = name, id
		lines, e := list(ctx, s.db, `SELECT l.id,l.position,l.formula,l.account_hint hint,a.account_code code,a.account_name name FROM journal_template_lines l LEFT JOIN chart_of_accounts a ON a.id=l.id_account WHERE l.id_journal_template=$1 AND l.deleted_at IS NULL ORDER BY l.line_order`, id)
		if e != nil {
			s.fail(w, 500)
			return
		}
		data["Lines"] = lines
		if path == "preview" {
			fragment = "transactionPreview"
			amount := q.Get("amount")
			if !money.MatchString(amount) {
				s.fail(w, 400)
				return
			}
			previewTotals(numbers(r.Context()), data, lines, amount)
		} else {
			fragment = "quickTransaction"
			data["Today"] = time.Now().Format(time.DateOnly)
			data["Accounts"], err = list(ctx, s.db, "SELECT id,account_code code,account_name name FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code")
			if err == nil {
				data["Projects"], err = list(ctx, s.db, "SELECT id,name FROM projects WHERE status='ACTIVE' ORDER BY name")
			}
		}
	} else if path == "quick/templates" {
		fragment = "quickChoices"
		err = s.quickChoices(r, data)
	} else {
		limit := 12
		if path == "new" {
			limit = 1000
		}
		data["Templates"], err = list(ctx, s.db, `SELECT id,template_name name FROM journal_templates WHERE is_current_version AND active AND deleted_at IS NULL AND strpos(lower(template_name),lower($1))>0 ORDER BY last_used_at DESC NULLS LAST,template_name LIMIT $2`, query, limit)
	}
	if err != nil {
		s.fail(w, 500)
		return
	}
	if path == "new" {
		data["NewTransaction"] = true
		s.accountPage(w, r, "Transaksi Baru", data, 200)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.ExecuteTemplate(w, fragment, data)
}
