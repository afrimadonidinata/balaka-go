package web

import (
	"context"
	"errors"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
)

type operation struct {
	Path, Title, Permission, Query string
	Actions                        []action
}
type action struct {
	Name, Label, Permission, Fields string
	Run                             func(context.Context, pgx.Tx, pgx.NamedArgs) error
}

var operations []operation
var choices = map[string]string{
	"bank":    "SELECT id,account_code||' · '||account_name AS label FROM chart_of_accounts WHERE active AND is_cash_bank ORDER BY account_code",
	"account": "SELECT id,account_code||' · '||account_name AS label FROM chart_of_accounts WHERE active AND NOT is_header ORDER BY account_code",
}

func execute(sql string) func(context.Context, pgx.Tx, pgx.NamedArgs) error {
	return func(ctx context.Context, tx pgx.Tx, args pgx.NamedArgs) error {
		tag, e := tx.Exec(ctx, sql, pgx.QueryExecModeExec, args)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return conflict
		}
		return nil
	}
}
func value(a pgx.NamedArgs, k string) string { v, _ := a[k].(string); return v }
func (s *Server) operations(w http.ResponseWriter, r *http.Request, user string, roles []string) bool {
	path, task, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	var current *operation
	var first string
	for i, m := range operations {
		if m.Path == path {
			current = &operations[i]
		}
		if path == "operations" && first == "" && security.Can(roles, m.Permission) {
			first = m.Path
		}
	}
	if current == nil && path != "operations" {
		return false
	}
	if current == nil {
		if first == "" {
			s.fail(w, 403)
		} else {
			redirect(w, r, "/"+first)
		}
		return true
	}
	if !security.Can(roles, current.Permission) {
		s.fail(w, 403)
		return true
	}
	ctx := r.Context()
	if path == "vendors" || path == "clients" {
		s.partyPage(w, r, roles, task, path == "clients")
		return true
	}
	billingPage := path == "invoices" || path == "bills"
	if path == "bills" && task != "" {
		if strings.Contains(task, "/") {
			s.billAction(w, r, roles, task)
			return true
		}
		if task == "new" && r.Method == "GET" || r.Method == "POST" && r.PostForm.Get("billForm") == "1" {
			if task == "new" {
				task = ""
			}
			s.billEditor(w, r, roles, task)
			return true
		}
	}
	if path == "invoices" && task != "" {
		if task == "new" && r.Method == "GET" || r.Method == "POST" && r.PostForm.Get("serviceForm") == "1" && !strings.Contains(task, "/") {
			if task == "new" {
				task = ""
			}
			s.serviceInvoice(w, r, roles, task)
			return true
		} else if strings.Contains(task, "/") {
			s.invoiceAction(w, r, roles, user, task)
			return true
		}
	}
	if billingPage && r.Method == "GET" && task != "" {
		s.billingDetail(w, r, roles, path, task)
		return true
	}
	if path == "projects" && task != "" && (r.Method == "GET" || r.PostForm.Has("projectForm") || strings.Contains(task, "/")) {
		s.projectPage(w, r, roles, task)
		return true
	}
	var forms []obj
	for _, a := range current.Actions {
		allowed := true
		for _, perm := range strings.Fields(a.Permission) {
			allowed = allowed && security.Can(roles, perm)
		}
		if !allowed {
			continue
		}
		submit := r.Method == "POST"
		if submit && task != a.Name {
			continue
		}
		var fields []obj
		args := pgx.NamedArgs{"actor": user}
		for _, spec := range strings.Fields(a.Fields) {
			parts := strings.Split(spec, ":")
			key, label, kind := parts[0], strings.ReplaceAll(parts[1], "_", " "), "text"
			if len(parts) > 2 {
				kind = parts[2]
			}
			optional := strings.HasSuffix(kind, "?")
			kind = strings.TrimSuffix(kind, "?")
			f := obj{"Name": key, "Label": label, "Kind": kind, "Optional": optional}
			if submit {
				v := strings.TrimSpace(r.PostForm.Get(key))
				if v == "" && !optional {
					s.fail(w, 400)
					return true
				}
				if kind == "date" && v != "" {
					if _, e := time.Parse(time.DateOnly, v); e != nil {
						s.fail(w, 400)
						return true
					}
				}
				if (kind == "money" || kind == "positive") && (!money.MatchString(v) || kind == "positive" && strings.Trim(v, "0.") == "") {
					s.fail(w, 400)
					return true
				}
				if strings.Contains(kind, ",") && !slices.Contains(strings.Split(kind, ","), v) {
					s.fail(w, 400)
					return true
				}
				if kind == "email" && v != "" {
					address, err := mail.ParseAddress(v)
					if err != nil || address.Address != v {
						s.fail(w, 400)
						return true
					}
				}
				if sql, ok := choices[kind]; ok && v != "" {
					var valid bool
					if e := s.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM ("+sql+") choice WHERE choice.id::text=$1)", v).Scan(&valid); e != nil {
						s.fail(w, 500)
						return true
					}
					if !valid {
						s.fail(w, 409)
						return true
					}
				}
				args[key] = v
			} else if path == "payroll" && kind == "run" {
				// The period card supplies the run ID. POST still validates it against choices.
				continue
			} else if sql, ok := choices[kind]; ok {
				rows, e := list(ctx, s.db, sql)
				if e != nil {
					s.fail(w, 500)
					return true
				}
				f["Select"] = true
				for _, row := range rows {
					if raw, ok := row["regional_amount"].(string); ok {
						row["label"] = row["label"].(string) + " · " + numbers(ctx).Number(raw)
					}
				}
				f["Options"] = rows
			} else if strings.Contains(kind, ",") {
				f["Values"] = strings.Split(kind, ",")
			}
			fields = append(fields, f)
		}
		if submit {
			var detail string
			err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				if billingPage && r.PostForm.Get("detail") == "1" && (task == "approve" || task == "pay") {
					doc := strings.TrimSuffix(path, "s")
					if err := tx.QueryRow(ctx, "SELECT "+doc+"_number FROM "+path+" WHERE id=$1", args["id"]).Scan(&detail); err != nil {
						return err
					}
				}
				return a.Run(ctx, tx, args)
			})
			var rule invoiceRule
			if detail != "" && (task == "pay" || path == "bills" && task == "approve") && (err == nil || errors.As(err, &rule)) {
				message := "Pembayaran berhasil dicatat"
				if task == "approve" {
					message = "Tagihan berhasil disetujui"
				}
				if err != nil {
					message = ""
				}
				s.billingRedirect(w, r, path, detail, string(rule), message)
				return true
			}
			if errors.Is(err, previewPayroll) {
				redirect(w, r, "/payroll?preview=1")
			} else if errors.Is(err, unsupportedPayroll) {
				http.Error(w, "Perhitungan tersedia Maret 2024–Februari 2027. Gunakan register aktual untuk periode lain.", 409)
			} else if err != nil {
				fmt.Printf("operation %s/%s failed (%T)\n", path, task, err)
				s.fail(w, 409)
			} else if detail != "" {
				redirect(w, r, "/"+path+"/"+url.PathEscape(detail)+"?saved="+task)
			} else {
				redirect(w, r, "/"+path+"?saved=1")
			}
			return true
		}
		forms = append(forms, obj{"Name": a.Name, "Label": a.Label, "Fields": fields})
	}
	if r.Method != "GET" || task != "" {
		s.fail(w, 403)
		return true
	}
	if path == "payroll" {
		s.payrollList(w, r, current, forms)
		return true
	}
	if path == "employees" {
		q := r.URL.Query()
		search, ptkp := strings.TrimSpace(q.Get("search")), q.Get("ptkp")
		rows, err := list(ctx, s.db, current.Query, pgx.NamedArgs{"search": search, "ptkp": ptkp})
		if err != nil {
			s.fail(w, 500)
			return true
		}
		s.accountPage(w, r, "employees", obj{
			"Forms": forms, "Rows": rows, "Saved": q.Has("saved"), "Search": search,
			"PTKP": ptkp, "Statuses": strings.Split(employeePTKP, ","),
			"CanSalary": security.Can(roles, "SALARY_COMPONENT_MANAGE"), "Salary": q.Get("salary"),
		}, 200)
		return true
	}
	if path == "projects" {
		s.projectList(w, r, obj{"Module": current, "Forms": forms, "Create": security.Can(roles, "PROJECT_CREATE"), "Saved": r.URL.Query().Has("saved")})
		return true
	}
	if path == "bills" {
		s.billList(w, r, obj{"Module": current, "Forms": forms, "Create": security.Can(roles, "BILL_CREATE"), "Saved": r.URL.Query().Has("saved")})
		return true
	}
	if path == "invoices" {
		data := obj{"Module": current, "Forms": forms, "Create": security.Can(roles, "INVOICE_CREATE"), "Saved": r.URL.Query().Has("saved")}
		s.invoiceList(w, r, data)
		return true
	}
	rows, e := list(ctx, s.db, current.Query, pgx.QueryExecModeExec, pgx.NamedArgs{"actor": user})
	if e != nil {
		s.fail(w, 500)
		return true
	}
	if path == "production-orders" {
		s.productionList(w, r, forms, rows)
		return true
	}
	if path == "inventory" {
		s.inventoryList(w, r, forms, rows)
		return true
	}
	if path == "evidence" {
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; connect-src 'self'")
	}
	var posted []obj
	if path == "evidence" && security.Can(roles, "EVIDENCE_MANAGE") {
		posted, e = list(ctx, s.db, postedChoices)
		if e != nil {
			s.fail(w, 500)
			return true
		}
	}
	s.accountPage(w, r, "operations", obj{"Posted": posted, "Export": security.Can(roles, "REPORT_EXPORT"), "Module": current, "Forms": forms, "Rows": rows, "Saved": r.URL.Query().Has("saved")}, 200)
	return true
}
