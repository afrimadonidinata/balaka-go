package web

import (
	"context"
	"embed"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"
)

//go:embed books/*.html
var bookPages embed.FS

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func list(ctx context.Context, q queryer, sql string, args ...any) ([]obj, error) {
	var items []obj
	err := q.QueryRow(ctx, "SELECT coalesce(json_agg(item),'[]') FROM ("+sql+") item", args...).Scan(&items)
	return items, err
}
func (s *Server) books(w http.ResponseWriter, r *http.Request, user string, roles []string) bool {
	root := strings.Split(r.URL.Path, "/")[1]
	switch root {
	case "bank-reconciliation":
		s.reconcile(w, r, user, roles)
	case "fiscal-periods":
		s.periods(w, r, user, roles)
	case "alerts":
		s.alerts(w, r, user, roles)
	case "reports":
		if r.URL.Path != "/reports/fiscal-closing" && r.URL.Path != "/reports/fiscal-closing/reverse" {
			s.reports(w, r, roles)
			return true
		}
		s.periods(w, r, user, roles)
	case "recurring", "transactions":
		s.activity(w, r, user, roles)
	case "journal-entries":
		if !security.Can(roles, "JOURNAL_VIEW") {
			s.fail(w, 403)
			break
		}
		search := strings.TrimSpace(r.URL.Query().Get("search"))
		rows, err := list(r.Context(), s.db, `SELECT transaction_date::text,t.id AS transaction_id,t.description,journal_number,
 account_code,account_name,debit_amount::text,credit_amount::text
 FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN chart_of_accounts a ON a.id=j.id_account
 WHERE j.deleted_at IS NULL AND j.voided_at IS NULL AND j.posted_at IS NOT NULL AND t.status='POSTED'
 AND ($1::text='' OR strpos(lower(concat_ws(' ',journal_number,t.description,account_code,account_name)),lower($1))>0)
 ORDER BY transaction_date DESC,transaction_number DESC,line_order LIMIT 500`, search)
		if err != nil {
			s.fail(w, 500)
			break
		}
		s.accountPage(w, r, "journal", obj{"Rows": rows, "Search": search,
			"CanCreate": security.Can(roles, "TRANSACTION_CREATE"), "CanView": security.Can(roles, "TRANSACTION_VIEW")}, 200)
	case "accounts":
		s.chart(w, r, user, roles, false)
	case "settings":
		if r.URL.Path != "/settings/company" {
			return false
		}
		s.company(w, r, user, roles)
	default:
		return false
	}
	return true
}
func (s *Server) company(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	if !security.Can(roles, "SETTINGS_EDIT") {
		s.fail(w, 403)
		return
	}
	f := r.PostForm
	month, _ := strconv.Atoi(f.Get("month"))
	if r.Method != "POST" || month < 1 || month > 12 || strings.TrimSpace(f.Get("companyName")) == "" {
		s.fail(w, 400)
		return
	}
	npwp := taxpayerDigits(f.Get("npwp"))
	if npwp != "" && !taxpayerNumber.MatchString(npwp) {
		s.fail(w, 400)
		return
	}
	tag, err := s.db.Exec(r.Context(), `UPDATE company_config SET npwp=CASE WHEN $11 THEN nullif($12,'') ELSE npwp END,company_name=$1,company_address=$2,company_email=$3,company_phone=$4,fiscal_year_start_month=$5,id_receivable_account=nullif($6,'')::uuid,id_payable_account=nullif($7,'')::uuid,updated_by=$8,updated_at=now(),row_version=row_version+1
 WHERE id::text=$9 AND row_version::text=$10 AND ($6='' OR EXISTS(SELECT FROM chart_of_accounts WHERE id::text=$6 AND active AND NOT is_header AND account_type='ASSET')) AND ($7='' OR EXISTS(SELECT FROM chart_of_accounts WHERE id::text=$7 AND active AND NOT is_header AND account_type='LIABILITY'))`, f.Get("companyName"), f.Get("address"), f.Get("email"), f.Get("phone"), month, f.Get("ar"), f.Get("ap"), user, f.Get("id"), f.Get("version"), f.Has("npwp"), npwp)
	if err != nil || tag.RowsAffected() != 1 {
		s.fail(w, 409)
		return
	}
	redirect(w, r, "/settings")
}
func (s *Server) companyForm(r *http.Request, data obj) error {
	var company obj
	if err := s.db.QueryRow(r.Context(), `SELECT row_to_json(c) FROM (SELECT id,row_version::text AS row_version,coalesce(company_logo_path,'')<>'' AS has_logo,coalesce(npwp,'') npwp,company_name,company_address,company_email,company_phone,fiscal_year_start_month,id_receivable_account,id_payable_account FROM company_config LIMIT 1)c`).Scan(&company); err != nil {
		return err
	}
	data["Company"] = company
	a, err := list(r.Context(), s.db, "SELECT id,account_code,account_name,account_type FROM chart_of_accounts WHERE active AND NOT is_header ORDER BY account_code")
	data["Chart"] = a
	return err
}

const chartSQL = "SELECT " + chartFields
const chartFields = `a.id,a.account_code AS "accountCode",a.account_name AS "accountName",coalesce(a.self_test_role,'') AS "selfTestRole",a.account_type AS "accountType",a.normal_balance AS "normalBalance",a.is_header AS "isHeader",a.is_cash_bank AS "isCashBank",a.cash_bank_source AS "cashBankSource",a.is_permanent AS permanent,a.active,a.description,a.level,a.id_parent AS "parentId",p.account_code AS "parentCode",a.row_version AS version FROM chart_of_accounts a LEFT JOIN chart_of_accounts p ON a.id_parent=p.id WHERE a.deleted_at IS NULL`

type chartFilter struct {
	id, code, kind, search           string
	activeOnly, rootsOnly, hierarchy bool
}

func chartAccounts(ctx context.Context, db queryer, f chartFilter) ([]obj, error) {
	query := chartSQL
	if f.hierarchy {
		query = "SELECT EXISTS(SELECT FROM chart_of_accounts c WHERE c.id_parent=a.id AND c.deleted_at IS NULL) AS children," + chartFields
	}
	rows, err := list(ctx, db, query+` AND ($1='' OR a.id::text=$1)
 AND ($2='' OR a.account_type=$2) AND ($3='' OR strpos(lower(a.account_code||' '||a.account_name),lower($3))>0)
 AND ($4='' OR a.account_code=$4) AND (NOT $5 OR a.active) AND (NOT $6 OR a.id_parent IS NULL)
 ORDER BY a.account_code`, f.id, f.kind, f.search, f.code, f.activeOnly, f.rootsOnly)
	if err == nil && len(rows) == 0 && (f.id != "" || f.code != "") {
		return nil, pgx.ErrNoRows
	}
	return rows, err
}

type accountRelations struct {
	children, linked, entries, configured bool
	parent, kind, balance                 string
}

func chartRelations(ctx context.Context, db queryer, id string) (accountRelations, error) {
	var a accountRelations
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM chart_of_accounts WHERE id_parent=a.id AND deleted_at IS NULL),
 EXISTS(SELECT FROM company_bank_accounts WHERE id_account=a.id AND active),
 EXISTS(SELECT FROM journal_entries WHERE id_account=a.id),
 EXISTS(SELECT FROM journal_template_lines WHERE id_account=a.id) OR EXISTS(SELECT FROM company_config WHERE a.id IN (id_receivable_account,id_payable_account,id_output_tax_account,id_input_tax_account)),
 coalesce(id_parent::text,''),account_type,normal_balance FROM chart_of_accounts a WHERE id::text=$1 AND deleted_at IS NULL`, id).Scan(&a.children, &a.linked, &a.entries, &a.configured, &a.parent, &a.kind, &a.balance)
	return a, err
}

type accountInput struct {
	AccountCode, AccountName, AccountType, NormalBalance, Description, ParentID string
	IsHeader                                                                    bool
	Permanent, IsCashBank                                                       *bool
	Version                                                                     *int64
}

func (s *Server) chart(w http.ResponseWriter, r *http.Request, user string, roles []string, api bool) {
	ctx := r.Context()
	tail := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api"), "/accounts"), "/")
	id, action, _ := strings.Cut(tail, "/")
	verb := r.Method
	if !api {
		if id == "new" {
			id = ""
			action = "new"
		}
		if verb == "POST" {
			switch action {
			case "edit", "activate", "deactivate":
				verb = "PUT"
			case "delete":
				verb = "DELETE"
			case "new":
			default:
				s.fail(w, 404)
				return
			}
		}
	}
	fail := func(code int, msg string) {
		if api {
			respond(w, code, obj{"error": map[int]string{400: "INVALID_REQUEST", 404: "NOT_FOUND", 409: "CONFLICT", 403: "FORBIDDEN", 500: "SERVER_ERROR"}[code], "message": msg})
		} else {
			s.fail(w, code)
		}
	}
	perm := map[string]string{"GET": "VIEW", "POST": "CREATE", "PUT": "EDIT", "DELETE": "DELETE"}[verb]
	if !api && verb == "GET" {
		if action == "new" {
			perm = "CREATE"
		} else if id != "" {
			perm = "EDIT"
		}
	}
	if !security.Can(roles, "ACCOUNT_"+perm) {
		fail(403, "Forbidden")
		return
	}
	if verb != "GET" && (verb == "POST") != (id == "") {
		fail(400, "Invalid account path")
		return
	}
	if verb == "GET" {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		size, _ := strconv.Atoi(q.Get("size"))
		if page < 0 || page > 1000000 {
			page = 0
		}
		if size < 1 || size > 500 {
			size = 100
		}
		rows, err := chartAccounts(ctx, s.db, chartFilter{hierarchy: !api && id == "", id: id, kind: q.Get("type"), search: q.Get("search")})
		if err == pgx.ErrNoRows {
			fail(404, "Account not found with id: "+id)
			return
		}
		if err != nil {
			fail(500, "Query failed")
			return
		}
		if api {
			if id != "" {
				respond(w, 200, rows[0])
				return
			}
			n := len(rows)
			respond(w, 200, obj{"content": rows[min(page*size, n):min((page+1)*size, n)], "totalElements": n, "number": page, "size": size, "totalPages": (n + size - 1) / size})
		} else if id != "" {
			s.chartForm(w, r, id, rows[0], "")
		} else if action == "new" {
			s.chartForm(w, r, "", nil, "")
		} else {
			s.chartList(w, r, roles, rows)
		}
		return
	}
	var in accountInput
	if verb != "DELETE" && action != "activate" && action != "deactivate" {
		if api {
			if !decode(r, &in) {
				fail(400, "Invalid request")
				return
			}
		} else {
			f := r.PostForm
			cash, permanent := f.Has("isCashBank"), f.Has("permanent")
			in = accountInput{AccountCode: f.Get("accountCode"), AccountName: f.Get("accountName"), AccountType: f.Get("accountType"), NormalBalance: f.Get("normalBalance"), Description: f.Get("description"), ParentID: f.Get("parentId"), IsHeader: f.Has("isHeader"), Permanent: &permanent, IsCashBank: &cash}
			if id != "" {
				v, e := strconv.ParseInt(f.Get("version"), 10, 64)
				if e != nil {
					s.fail(w, 400)
					return
				}
				in.Version = &v
			}
		}
		if strings.TrimSpace(in.AccountCode) == "" || strings.TrimSpace(in.AccountName) == "" {
			fields := obj{}
			if strings.TrimSpace(in.AccountCode) == "" {
				fields["accountCode"] = "Kode akun wajib diisi"
			}
			if strings.TrimSpace(in.AccountName) == "" {
				fields["accountName"] = "Nama akun wajib diisi"
			}
			if api {
				respond(w, 400, obj{"error": "VALIDATION_ERROR", "fieldErrors": fields})
			} else {
				s.chartForm(w, r, id, nil, "Kode dan nama akun wajib diisi")
			}
			return
		}
	}
	if !api && (action == "edit" || action == "new") && in.ParentID == "" && in.AccountType == "" {
		s.chartForm(w, r, id, nil, "Tipe akun harus diisi untuk akun tanpa induk")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(500, "Database unavailable")
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "LOCK TABLE chart_of_accounts IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		fail(500, "Lock failed")
		return
	}
	level := 1
	if in.ParentID != "" {
		if tx.QueryRow(ctx, "SELECT level+1,account_type,normal_balance FROM chart_of_accounts WHERE id::text=$1 AND active AND NOT is_cash_bank AND id::text<>$2", in.ParentID, id).Scan(&level, &in.AccountType, &in.NormalBalance) != nil {
			fail(400, "Invalid parent")
			return
		}
	}
	if id != "" {
		a, e := chartRelations(ctx, tx, id)
		if e == pgx.ErrNoRows {
			fail(404, "Account not found with id: "+id)
			return
		}
		if e != nil {
			fail(500, "Query failed")
			return
		}
		used := a.entries || a.configured
		if !api && verb == "DELETE" && a.entries {
			s.billingRedirect(w, r, "accounts", "", "Akun dengan entri jurnal tidak dapat dihapus", "")
			return
		}
		if a.children && (verb == "DELETE" || action == "deactivate") {
			if api {
				fail(409, "Cannot delete account with child accounts")
			} else {
				s.billingRedirect(w, r, "accounts", "", "Akun dengan akun anak tidak dapat dihapus atau dinonaktifkan", "")
			}
			return
		}
		if (a.linked || used) && (verb == "DELETE" || action == "deactivate") || a.linked && in.IsCashBank != nil && !*in.IsCashBank || a.children && in.IsCashBank != nil && *in.IsCashBank {
			fail(409, "Account in use")
			return
		}
		if verb == "PUT" && action != "activate" && action != "deactivate" && (a.children && a.parent != in.ParentID || (used || a.children) && (a.kind != in.AccountType || a.balance != in.NormalBalance || used && in.IsHeader)) {
			fail(409, "Account in use")
			return
		}
	}
	switch {
	case verb == "DELETE":
		_, err = tx.Exec(ctx, "UPDATE chart_of_accounts SET active=false,deleted_at=now(),updated_by=$2 WHERE id=$1", id, user)
	case action == "activate" || action == "deactivate":
		_, err = tx.Exec(ctx, "UPDATE chart_of_accounts SET active=$2,row_version=row_version+1,updated_by=$3 WHERE id=$1", id, action == "activate", user)
	default:
		var duplicate bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM chart_of_accounts WHERE account_code=$1 AND id::text<>$2)", in.AccountCode, id).Scan(&duplicate); err != nil || duplicate {
			if err != nil {
				fail(500, "Query failed")
				return
			}
			if api {
				fail(400, "Account code already exists: "+in.AccountCode)
			} else {
				tx.Rollback(ctx)
				s.chartForm(w, r, id, nil, "Kode akun sudah digunakan: "+in.AccountCode)
			}
			return
		}
		args := []any{in.AccountCode, in.AccountName, in.AccountType, in.NormalBalance, in.Description, in.IsHeader, in.Permanent, in.IsCashBank, level, in.ParentID, user}
		if id == "" {
			err = tx.QueryRow(ctx, `INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance,description,is_header,is_permanent,is_cash_bank,cash_bank_source,level,id_parent,created_by) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,coalesce($7,$3::varchar NOT IN ('REVENUE','EXPENSE')),coalesce($8,false),CASE WHEN $8 THEN 'EXPLICIT' END,$9,nullif($10,'')::uuid,$11) RETURNING id::text`, args...).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE chart_of_accounts SET account_code=$1,account_name=$2,account_type=$3,normal_balance=$4,description=$5,is_header=$6,is_permanent=coalesce($7,is_permanent),is_cash_bank=coalesce($8,is_cash_bank),cash_bank_source=CASE WHEN $8::boolean IS NULL THEN cash_bank_source WHEN $8 THEN 'EXPLICIT' END,level=$9,id_parent=nullif($10,'')::uuid,updated_by=$11,updated_at=now(),row_version=row_version+1 WHERE id=$12 AND ($13::bigint IS NULL OR row_version=$13) RETURNING id::text`, append(args, id, in.Version)...).Scan(&id)
			if err == pgx.ErrNoRows {
				fail(409, "Stale account")
				return
			}
		}
	}
	if err != nil {
		fail(400, "Invalid account")
		return
	}
	if !api && (action == "edit" || action == "new") && r.PostForm.Has("selfTestRole") {
		if _, err = tx.Exec(ctx, "UPDATE chart_of_accounts SET self_test_role=nullif($1,'') WHERE id=$2", r.PostForm.Get("selfTestRole"), id); err != nil {
			fail(400, "Invalid self-test role")
			return
		}
	}
	rows, e := list(ctx, tx, chartSQL+" AND a.id::text=$1", id)
	if e != nil || tx.Commit(ctx) != nil {
		fail(409, "Update failed")
		return
	}
	if !api {
		message := map[string]string{"new": "ditambahkan", "edit": "diperbarui", "activate": "diaktifkan", "deactivate": "dinonaktifkan", "delete": "dihapus"}
		s.billingRedirect(w, r, "accounts", "", "", "Akun berhasil "+message[action])
		return
	}
	if verb == "DELETE" {
		w.WriteHeader(204)
		return
	}
	status := 200
	if verb == "POST" {
		status = 201
	}
	respond(w, status, rows[0])
}
func isAccountAPI(path string) bool {
	return path == "/api/accounts" || strings.HasPrefix(path, "/api/accounts/")
}
