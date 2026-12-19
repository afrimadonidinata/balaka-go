package web

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"strings"
	"time"
)

type endpoint struct {
	permission string
	run        func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error)
}

var endpoints = map[string]endpoint{}

// The same transaction can back a session form and a scoped API request.
func registerEndpoint(key, scope, permission string, run func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error)) {
	if _, ok := endpoints[key]; ok {
		panic(key)
	}
	endpoints[key] = endpoint{permission, run}
	if scope != "" {
		resourceRules[key] = resourceRule{scope, permission}
	}
}
func permitted(roles []string, permissions string) bool {
	if permissions == "" {
		return false
	}
	for _, group := range strings.Fields(permissions) {
		ok := false
		for _, p := range strings.Split(group, "|") {
			ok = ok || security.Can(roles, p)
		}
		if !ok {
			return false
		}
	}
	return true
}

func endpointKey(r *http.Request) (string, string, string) {
	if strings.ContainsAny(r.URL.Path, "{}") {
		return "", "", ""
	}
	parts := strings.Split(r.URL.Path, "/")
	var id, child string
	if len(parts) == 5 && strings.HasPrefix(r.URL.Path, "/api/payroll/reconciliation/") {
		if _, err := time.Parse("2006-01", parts[4]); err == nil {
			return r.Method + " /api/payroll/reconciliation/{period}", parts[4], ""
		}
	}
	for i, v := range parts {
		if uuid.MatchString(v) {
			if id == "" {
				id = v
				parts[i] = "{id}"
			} else if child == "" {
				child = v
				parts[i] = "{child}"
			}
		}
	}
	return r.Method + " " + strings.Join(parts, "/"), id, child
}

func (s *Server) serveEndpoint(w http.ResponseWriter, r *http.Request, user string, roles []string, key string) {
	ep := endpoints[key]
	if !permitted(roles, ep.permission) {
		problem(w, 403, "forbidden")
		return
	}
	api := strings.HasPrefix(r.URL.Path, "/api/")
	a := pgx.NamedArgs{}
	if api && r.Method != "GET" && r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		var data map[string]any
		d := json.NewDecoder(r.Body)
		d.UseNumber()
		if d.Decode(&data) != nil || data == nil || d.Decode(new(any)) != io.EOF {
			problem(w, 400, "invalid_request")
			return
		}
		for k, v := range data {
			switch x := v.(type) {
			case string:
				a[k] = x
			case json.Number:
				a[k] = x.String()
			case bool:
				a[k] = x
			case []any:
				a[k] = x
			}
		}
	} else {
		for k, v := range r.PostForm {
			a[k] = v[0]
		}
	}
	_, id, child := endpointKey(r)
	a["id"], a["child"], a["actor"] = id, child, user
	a["request"] = r
	a["server"] = s
	a["roles"] = roles
	for _, k := range []string{"year", "month", "period", "before", "from", "to", "asOf", "returnYear", "graceDays"} {
		if r.URL.Query().Has(k) {
			a[k] = r.URL.Query().Get(k)
		}
	}
	if strings.HasSuffix(key, "/{period}") {
		a["period"] = id
	}
	var result any
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var e error
		result, e = ep.run(ctx, tx, a)
		return e
	})
	if err != nil {

		if cleanup, ok := a["cleanup"].(func()); ok {
			cleanup()
		}
		switch {
		case errors.Is(err, invalid):
			problem(w, 400, "invalid_request")
		case errors.Is(err, pgx.ErrNoRows):
			problem(w, 404, "not_found")
		default:
			problem(w, 409, "conflict")
		}
		return
	}
	if file, ok := result.(archive); ok {
		w.Header().Set("Content-Disposition", security.Attachment("clients.zip"))
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(file)
		return
	}
	if r.Method == "DELETE" && result == nil {
		w.WriteHeader(204)
		return
	}
	if result == nil {
		result = obj{"success": true}
	}
	status := 200
	if _, ok := result.(createdRow); ok {
		status = 201
	}
	respond(w, status, result)
}

type createdRow struct {
	ID string `json:"id"`
}

func insertRow(sql string) func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error) {
	return func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
		var row createdRow
		err := tx.QueryRow(ctx, sql+" RETURNING id::text", pgx.QueryExecModeExec, a).Scan(&row.ID)
		return row, err
	}
}
func mutate(sql string) func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error) {
	return perform(execute(sql))
}
func perform(fn func(context.Context, pgx.Tx, pgx.NamedArgs) error) func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error) {
	return func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) { return nil, fn(ctx, tx, a) }
}
func readRows(sql string) func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error) {
	return func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
		var data json.RawMessage
		err := tx.QueryRow(ctx, "SELECT coalesce(json_agg(records),'[]') FROM ("+sql+") records", pgx.QueryExecModeExec, a).Scan(&data)
		return data, err
	}
}

func init() {
	registerEndpoint("POST /api/drafts", "drafts:create", "TRANSACTION_CREATE", insertRow(`INSERT INTO draft_transactions(id,source,id_suggested_template,merchant_name,amount,transaction_date,created_by)
 SELECT gen_random_uuid(),'API',id,@description,@amount::numeric,@transactionDate::date,@actor FROM journal_templates WHERE id=@templateId::uuid AND active AND is_current_version AND deleted_at IS NULL AND @amount::numeric>0`))
	registerEndpoint("POST /api/transactions/bulk-post", "transactions:post", "TRANSACTION_POST", perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
		ids, _ := a["transactionIds"].([]any)
		if len(ids) == 0 {
			return invalid
		}
		for _, raw := range ids {
			id, ok := raw.(string)
			if !ok || !uuid.MatchString(id) {
				return invalid
			}
			if e := postJournal(ctx, tx, id, value(a, "actor")); e != nil {
				return e
			}
		}
		return nil
	}))
	registerEndpoint("DELETE /api/transactions/purge-voided", "transactions:post", "TRANSACTION_PURGE", purgeVoided)
	registerEndpoint("POST /api/analysis/reports", "analysis:write", "ANALYSIS_REPORT_CREATE", insertRow(`INSERT INTO analysis_reports(id,title,report_type,executive_summary,created_by) SELECT gen_random_uuid(),@title::text,@reportType::text,@executiveSummary,@actor WHERE trim(@title::text)<>'' AND trim(@reportType::text)<>''`))
	registerEndpoint("GET /api/analysis/reports", "analysis:read", "ANALYSIS_REPORT_VIEW", readRows(`SELECT id,title,report_type "reportType",created_at "createdAt" FROM analysis_reports WHERE deleted_at IS NULL ORDER BY created_at DESC`))
	registerEndpoint("POST /analysis-reports/{id}/delete", "", "ANALYSIS_REPORT_DELETE", mutate("UPDATE analysis_reports SET deleted_at=now(),updated_by=@actor WHERE id=@id::uuid AND deleted_at IS NULL"))
	registerEndpoint("POST /drafts/{id}/reject", "", "DRAFT_REJECT", mutate(`UPDATE draft_transactions SET status='REJECTED',processed_at=now(),processed_by=@actor,rejection_reason=@reason::text WHERE id=@id::uuid AND status='PENDING' AND trim(@reason::text)<>''`))
	registerEndpoint("DELETE /drafts/{id}", "", "DRAFT_REJECT", mutate("DELETE FROM draft_transactions WHERE id=@id::uuid AND status IN ('PENDING','REJECTED')"))
	registerEndpoint("POST /fiscal-periods/new", "", "FISCAL_PERIOD_MANAGE", insertRow("INSERT INTO fiscal_periods(year,month) SELECT @year::int,@month::int WHERE @month::int BETWEEN 1 AND 12 AND @year::int BETWEEN 2000 AND 2100"))
	registerEndpoint("POST /tax-calendar/complete/{id}", "", "TAX_CALENDAR_MANAGE", insertRow(`INSERT INTO tax_deadline_completions(id_tax_deadline,year,month,completed_date,reference_number,completed_by) SELECT id,@year::int,@month::int,@completedDate::date,@referenceNumber,@actor FROM tax_deadlines WHERE id=@id::uuid AND active AND @month::int BETWEEN 1 AND 12`))
	registerEndpoint("POST /tax-calendar/uncomplete/{id}", "", "TAX_CALENDAR_MANAGE", mutate("DELETE FROM tax_deadline_completions WHERE id=@id::uuid AND year=@year::int AND month=@month::int"))
}
func purgeVoided(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
	before := value(a, "before")
	if before != "" {
		if _, err := time.Parse(time.DateOnly, before); err != nil {
			return nil, invalid
		}
	}
	var data json.RawMessage
	// Lock the selection before deleting any children. A remaining foreign key
	// aborts the whole transaction, including journal cleanup.
	rows, err := list(ctx, tx, `SELECT id
 FROM transactions WHERE status='VOID' AND deleted_at IS NULL AND ($1::text='' OR transaction_date<nullif($1,'')::date) ORDER BY transaction_date,id FOR UPDATE`, before)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row["id"].(string))
	}
	for _, table := range []string{"journal_entries", "transaction_tags"} {
		if _, err = tx.Exec(ctx, "DELETE FROM "+table+" WHERE id_transaction=ANY($1::text[]::uuid[])", ids); err != nil {
			return nil, err
		}
	}
	err = tx.QueryRow(ctx, `WITH gone AS (DELETE FROM transactions WHERE id=ANY($1::text[]::uuid[]) AND status='VOID' RETURNING id,transaction_number "transactionNumber",transaction_date "transactionDate",amount,description,void_reason "voidReason",voided_at "voidedAt",voided_by "voidedBy")
 SELECT json_build_object('purgedCount',count(*),'purgedTransactions',coalesce(json_agg(gone ORDER BY "transactionDate",id),'[]')) FROM gone`, ids).Scan(&data)
	return data, err
}
