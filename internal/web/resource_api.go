package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

// A token scope can cover several resources. Each operation also needs its own role permission.
type resourceRule struct{ scope, permission string }

var resourceRules = map[string]resourceRule{
	"POST /api/drafts":                               {"drafts:create", "TRANSACTION_CREATE"},
	"GET /api/templates/{id}":                        {"templates:read", "TEMPLATE_VIEW"},
	"GET /api/templates":                             {"templates:read", "TEMPLATE_VIEW"},
	"POST /api/templates":                            {"templates:write", "TEMPLATE_CREATE"},
	"PUT /api/templates/{id}":                        {"templates:write", "TEMPLATE_EDIT"},
	"DELETE /api/templates/{id}":                     {"templates:write", "TEMPLATE_DELETE"},
	"POST /api/drafts/{id}/reject":                   {"drafts:approve", "DRAFT_REJECT"},
	"GET /api/bank-reconciliation/parser-configs":    {"bank-recon:read", "BANK_RECONCILIATION_VIEW"},
	"POST /api/bank-reconciliation/parser-configs":   {"bank-recon:write", "BANK_RECONCILIATION_CONFIG"},
	"GET /api/fiscal-adjustments":                    {"tax-export:read", "FISCAL_PERIOD_VIEW"},
	"POST /api/fiscal-adjustments":                   {"tax-export:write", "FISCAL_PERIOD_MANAGE"},
	"POST /api/fiscal-adjustments/loss-carryforward": {"tax-export:write", "FISCAL_PERIOD_MANAGE"},
	"GET /api/payroll":                               {"tax-export:read", "PAYROLL_VIEW"},
	"POST /api/payroll":                              {"payroll:write", "PAYROLL_CREATE"},
	"DELETE /api/payroll/{id}":                       {"payroll:write", "PAYROLL_CREATE"},
	"GET /api/employees":                             {"tax-export:read", "EMPLOYEE_VIEW"},
	"POST /api/employees":                            {"payroll:write", "EMPLOYEE_CREATE"},
	"GET /api/salary-components":                     {"tax-export:read", "SALARY_COMPONENT_VIEW"},
	"POST /api/salary-components":                    {"payroll:write", "SALARY_COMPONENT_MANAGE"},
}

func (s *Server) resourceAPI(w http.ResponseWriter, r *http.Request, user string, roles []string, key, id string) {
	ctx := r.Context()
	var query string
	var args []any
	switch key {
	case "POST /api/drafts":
		var in posting
		if !decode(r, &in) {
			problem(w, 400, "invalid_request")
			return
		}
		var draft obj
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			transactionID, e := createTemplateDraft(ctx, tx, in, user)
			if e != nil {
				return e
			}
			draft, e = journalView(ctx, tx, transactionID)
			return e
		})
		if detail, ok := err.(*correctionError); ok {
			detail.write(w)
			return
		}
		if err == conflict {
			problem(w, 409, "conflict")
			return
		}
		if err != nil {
			problem(w, 400, "invalid_journal")
			return
		}
		respond(w, 201, draft)
		return
	case "GET /api/templates/{id}", "GET /api/templates", "POST /api/templates", "PUT /api/templates/{id}", "DELETE /api/templates/{id}":
		if r.Method == "GET" {
			var items []journalTemplate
			err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				if id != "" {
					item, e := findTemplate(ctx, tx, id)
					if e != nil {
						return e
					}
					items = []journalTemplate{item}
					return nil
				}
				var e error
				items, e = listTemplates(ctx, tx, templateFilter{Category: r.URL.Query().Get("category")})
				return e
			})
			if errors.Is(err, pgx.ErrNoRows) {
				problem(w, 404, "not_found")
				return
			}
			if err != nil {
				problem(w, 500, "database")
				return
			}
			type templateResponse struct {
				journalTemplate
				DisplayName string `json:"name"`
			}
			result := make([]templateResponse, len(items))
			for i, item := range items {
				result[i] = templateResponse{item, item.Name}
			}
			if id != "" {
				respond(w, 200, result[0])
				return
			}
			respond(w, 200, result)
			return
		}
		action := ""
		if r.Method == "DELETE" {
			action = "delete"
		}
		s.templateMutation(w, r, user, id, action, true, roles)
		return
	case "POST /api/drafts/{id}/reject":
		s.rejectDraft(w, r, user, id)
		return
	case "GET /api/bank-reconciliation/parser-configs":
		query = `SELECT id,bank_type "bankType",config_name "configName",date_column "dateColumn",description_column "descriptionColumn",date_format "dateFormat" FROM bank_statement_parser_configs WHERE active ORDER BY config_name`
	case "GET /api/employees":
		query = `SELECT id,employee_id "employeeId",name,hire_date "hireDate" FROM employees WHERE active ORDER BY employee_id`
	case "GET /api/salary-components":
		query = `SELECT id,code,name,component_type "componentType" FROM salary_components WHERE active ORDER BY code`
	case "GET /api/payroll":
		query = `SELECT id,payroll_period "payrollPeriod",status FROM payroll_runs ORDER BY payroll_period DESC`
	case "GET /api/fiscal-adjustments":
		year, e := strconv.Atoi(r.URL.Query().Get("year"))
		if e != nil || year < 2000 || year > 2100 {
			problem(w, 400, "invalid_year")
			return
		}
		query = `SELECT id,year,description,adjustment_category "adjustmentCategory",adjustment_direction "adjustmentDirection",amount FROM fiscal_adjustments WHERE year=$1 ORDER BY description,id`
		args = []any{year}
	case "DELETE /api/payroll/{id}":
		result, e := s.db.Exec(ctx, "DELETE FROM payroll_runs WHERE id=$1 AND status='DRAFT' AND id_transaction IS NULL", id)
		if e != nil || result.RowsAffected() != 1 {
			problem(w, 409, "conflict")
			return
		}
		w.WriteHeader(204)
		return
	default:
		s.createResource(w, r, key)
		return
	}
	var data json.RawMessage
	if err := s.db.QueryRow(ctx, "SELECT coalesce(json_agg(row_data),'[]') FROM ("+query+") row_data", args...).Scan(&data); err != nil {
		problem(w, 500, "database")
		return
	}
	respond(w, 200, data)
}

func (s *Server) createResource(w http.ResponseWriter, r *http.Request, key string) {
	var in struct {
		Year, OriginYear, DateColumn, DescriptionColumn                                   int
		AdjustmentCategory, AdjustmentDirection, Description, PayrollPeriod               string
		EmployeeID, Name, HireDate, Code, ComponentType, BankType, ConfigName, DateFormat string
		Amount, OriginalAmount                                                            json.Number
	}
	if !decode(r, &in) {
		problem(w, 400, "invalid_request")
		return
	}
	positive := func(n json.Number) bool { return money.MatchString(n.String()) && strings.Trim(n.String(), "0.") != "" }
	var query string
	var args []any
	switch key {
	case "POST /api/payroll":
		start, e := time.Parse("2006-01", in.PayrollPeriod)
		if e == nil && start.Year() >= 2000 && start.Year() <= 2100 {
			query = "INSERT INTO payroll_runs(payroll_period,period_start,period_end) VALUES($1,$2,$3)"
			args = []any{in.PayrollPeriod, start, start.AddDate(0, 1, -1)}
		}
	case "POST /api/fiscal-adjustments":
		if in.Year >= 2000 && in.Year <= 2100 && strings.TrimSpace(in.Description) != "" && positive(in.Amount) {
			query = "INSERT INTO fiscal_adjustments(year,description,adjustment_category,adjustment_direction,status,source,amount) VALUES($1,$2,$3,$4,'CONFIRMED','MANUAL',$5::text::numeric)"
			args = []any{in.Year, in.Description, in.AdjustmentCategory, in.AdjustmentDirection, in.Amount.String()}
		}
	case "POST /api/fiscal-adjustments/loss-carryforward":
		if in.OriginYear >= 2000 && in.OriginYear <= 2100 && positive(in.OriginalAmount) {
			query = "INSERT INTO fiscal_loss_carryforwards(origin_year,original_amount,remaining_amount,expiry_year) VALUES($1,$2::text::numeric,$2::text::numeric,$3)"
			args = []any{in.OriginYear, in.OriginalAmount.String(), in.OriginYear + 5}
		}
	case "POST /api/employees":
		date, e := time.Parse(time.DateOnly, in.HireDate)
		if e == nil && strings.TrimSpace(in.EmployeeID) != "" && strings.TrimSpace(in.Name) != "" {
			query = "INSERT INTO employees(employee_id,name,hire_date) VALUES($1,$2,$3)"
			args = []any{in.EmployeeID, in.Name, date}
		}
	case "POST /api/salary-components":
		if strings.TrimSpace(in.Code) != "" && strings.TrimSpace(in.Name) != "" && (in.ComponentType == "EARNING" || in.ComponentType == "DEDUCTION" || in.ComponentType == "COMPANY_CONTRIBUTION") {
			query = "INSERT INTO salary_components(code,name,component_type) VALUES($1,$2,$3)"
			args = []any{in.Code, in.Name, in.ComponentType}
		}
	case "POST /api/bank-reconciliation/parser-configs":
		if in.BankType != "" && in.ConfigName != "" && in.DateFormat != "" && in.DateColumn >= 0 && in.DescriptionColumn >= 0 && in.DateColumn != in.DescriptionColumn {
			query = "INSERT INTO bank_statement_parser_configs(id,bank_type,config_name,date_column,description_column,date_format) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5)"
			args = []any{in.BankType, in.ConfigName, in.DateColumn, in.DescriptionColumn, in.DateFormat}
		}
	}
	if query == "" {
		problem(w, 400, "invalid_request")
		return
	}
	var id string
	if err := s.db.QueryRow(r.Context(), query+" RETURNING id::text", args...).Scan(&id); err != nil {
		problem(w, 409, "conflict")
		return
	}
	respond(w, 201, obj{"id": id})
}

func (s *Server) rejectDraft(w http.ResponseWriter, r *http.Request, user, id string) {
	var in struct{ Reason string }
	if !decode(r, &in) || strings.TrimSpace(in.Reason) == "" {
		problem(w, 400, "invalid_request")
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return rejectReceiptDraft(ctx, tx, id, user, in.Reason) })
	if err != nil {
		problem(w, 409, "conflict")
		return
	}
	respond(w, 200, obj{"draftId": id, "status": "REJECTED"})
}

func webJSONAction(r *http.Request) (string, string) {
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) == 3 && parts[1] == "transactions" && uuid.MatchString(parts[2]) && r.Method == "DELETE" {
		return "delete", parts[2]
	}
	if len(parts) == 4 && parts[1] == "transactions" && parts[2] == "api" && uuid.MatchString(parts[3]) && r.Method == "PUT" {
		return "edit", parts[3]
	}
	if len(parts) > 1 && r.Method == "POST" && parts[1] == "transactions" {
		if r.URL.Path == "/transactions/journal-entry" {
			return "manual", ""
		}
		if len(parts) == 4 && uuid.MatchString(parts[2]) && parts[3] == "post" {
			return "post", parts[2]
		}
		if r.URL.Path == "/transactions/api" {
			return "create", ""
		}
		if len(parts) == 5 && parts[2] == "api" && uuid.MatchString(parts[3]) && (parts[4] == "post" || parts[4] == "void") {
			return parts[4], parts[3]
		}
	}
	if len(parts) < 4 || parts[2] != "api" || !uuid.MatchString(parts[3]) {
		return "", ""
	}
	if parts[1] == "transactions" && len(parts) == 4 && r.Method == "DELETE" {
		return "delete", parts[3]
	}
	if parts[1] == "drafts" && len(parts) == 5 && r.Method == "POST" && (parts[4] == "approve" || parts[4] == "reject") {
		return parts[4], parts[3]
	}
	return "", ""
}
func (s *Server) webJSON(w http.ResponseWriter, r *http.Request, user string, roles []string, action, id string) {
	perm := map[string]string{"edit": "TRANSACTION_EDIT", "manual": "TRANSACTION_CREATE", "create": "TRANSACTION_CREATE", "post": "TRANSACTION_POST", "void": "TRANSACTION_VOID", "delete": "TRANSACTION_DELETE", "reject": "DRAFT_REJECT", "approve": "DRAFT_APPROVE"}[action]
	if !security.Can(roles, perm) {
		problem(w, 403, "forbidden")
		return
	}
	switch action {
	case "create", "post", "void", "edit", "manual":
		if action == "manual" && r.URL.Query().Get("post") == "true" {
			if !security.Can(roles, "TRANSACTION_POST") {
				problem(w, 403, "forbidden")
				return
			}
			action = "manual-post"
		}
		s.sessionTransactionWrite(w, r, user, action, id)
	case "reject":
		s.rejectDraft(w, r, user, id)
	case "approve":
		s.reviewApproval(w, r, user, id, true)
	case "delete":
		ctx := r.Context()
		if err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return changeJournal(ctx, tx, id, user, "delete", r) }); err != nil {
			problem(w, 409, "conflict")
			return
		}
		respond(w, 200, obj{"id": id})
	}
}
