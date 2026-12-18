package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type authFixture struct {
	t                *testing.T
	h                http.Handler
	db               *pgxpool.Pool
	sid, csrf, token string
}

func (f *authFixture) send(method, path, body string, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	r := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
	if strings.HasPrefix(body, "{") {
		r.Header.Set("Content-Type", "application/json")
	} else {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if f.sid != "" || path == "/login" {
		r.AddCookie(&http.Cookie{Name: "sid", Value: f.sid})
		r.AddCookie(&http.Cookie{Name: "csrf", Value: "testcsrf"})
		if f.csrf != "" {
			r.Header.Set("X-CSRF-TOKEN", f.csrf)
		}
	}
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != status {
		f.t.Fatalf("%s %s got %d want %d", method, path, w.Code, status)
	}
	return w
}

func (f *authFixture) json(method, path, body string, status int) obj {
	f.t.Helper()
	var data obj
	if err := json.Unmarshal(f.send(method, path, body, status).Body.Bytes(), &data); err != nil {
		f.t.Fatal(err)
	}
	return data
}

func (f *authFixture) scalar(query string, args ...any) string {
	f.t.Helper()
	var v string
	if err := f.db.QueryRow(f.t.Context(), query, args...).Scan(&v); err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *authFixture) login(role string) {
	f.t.Helper()
	w := f.send("POST", "/login", "_csrf=testcsrf&username=auth-"+role+"&password=wizardpass123", 303)
	for _, c := range w.Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	if f.sid == "" {
		f.t.Fatal("login failed")
	}
}

func (f *authFixture) device() {
	f.t.Helper()
	code := f.json("POST", "/api/device/code", `{"clientId":"auth-test"}`, 200)
	f.send("POST", "/device/authorize", "_csrf=testcsrf&userCode="+code["userCode"].(string), 303)
	issued := f.json("POST", "/api/device/token", fmt.Sprintf(`{"deviceCode":%q}`, code["deviceCode"]), 200)
	f.token = issued["accessToken"].(string)
	f.sid = ""
	if issued["scope"] != security.AllScopes || f.scalar("SELECT scopes FROM device_tokens WHERE id=$1", strings.Split(f.token, ".")[0]) != security.AllScopes {
		f.t.Fatal("device scopes")
	}
}

func (f *authFixture) service(scopes string) {
	f.t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("fixture"), bcrypt.MinCost)
	if err != nil {
		f.t.Fatal(err)
	}
	client := f.scalar(`INSERT INTO api_clients(client_id,client_secret_hash,name,scopes,id_user)
 SELECT gen_random_uuid()::text,$1,'auth-test',$2,id FROM users WHERE username='wizard' RETURNING client_id`, string(hash), scopes)
	f.token = ""
	f.sid = ""
	f.token = f.json("POST", "/api/oauth/token", "grant_type=client_credentials&client_secret=fixture&client_id="+client, 200)["access_token"].(string)
}

func (f *authFixture) snapshot() string {
	f.t.Helper()
	var parts []string
	for _, table := range strings.Fields("clients vendors projects project_milestones project_payment_terms invoices bills fiscal_periods payroll_runs fiscal_adjustments fiscal_loss_carryforwards draft_transactions transactions journal_entries employees salary_components chart_of_accounts journal_templates bank_statement_parser_configs amortization_schedules tax_deadline_completions") {
		parts = append(parts, "(SELECT md5(coalesce(string_agg(row_data::text,'' ORDER BY id),'')) FROM "+table+" row_data)")
	}
	return f.scalar("SELECT " + strings.Join(parts, "||"))
}

func checkAuthorization(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	newFixture := func(t *testing.T) *authFixture {
		h, e := New(t.Context(), db, cfg)
		if e != nil {
			t.Fatal(e)
		}
		return &authFixture{t: t, h: h, db: db, csrf: "testcsrf"}
	}
	base := newFixture(t)
	if submit(base.h, "it-service") != 303 {
		t.Fatal("setup")
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	run(`WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'auth-'||role,password,role,false FROM users CROSS JOIN unnest(ARRAY['AUDITOR','STAFF','EMPLOYEE','ACCOUNTANT','ADMIN']) role WHERE username='wizard' RETURNING id,full_name)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,full_name FROM u;
 INSERT INTO clients(code,name,active) VALUES('AUTH','Auth Client',true),('AUTHOFF','Inactive',false);
 INSERT INTO vendors(code,name,active) VALUES('AUTH','Auth Vendor',true),('AUTHOFF','Inactive',false);
 INSERT INTO projects(code,name,id_client,contract_value) SELECT 'AUTH','Auth Project',id,1000000 FROM clients WHERE code='AUTH';
 INSERT INTO project_milestones(id_project,sequence,name,weight_percent) SELECT id,1,'Auth Milestone',50 FROM projects WHERE code='AUTH';
 INSERT INTO project_payment_terms(id_project,sequence,name,amount,due_trigger) SELECT id,1,'Auth Term',1000000,'ON_SIGNING' FROM projects WHERE code='AUTH';
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount) SELECT 'AUTH-INV',id,current_date,current_date+30,1000000 FROM clients WHERE code='AUTH';
 INSERT INTO bills(bill_number,id_vendor,bill_date,due_date,amount) SELECT 'AUTH-BILL',id,current_date,current_date+30,1000000 FROM vendors WHERE code='AUTH';
 INSERT INTO fiscal_periods(year,month) VALUES(2041,1);`)
	id := base.scalar("SELECT id::text FROM journal_templates WHERE template_name='Setoran Modal'")
	draft := base.scalar("INSERT INTO draft_transactions(source,merchant_name,amount,transaction_date) VALUES('API','Auth',1000,current_date) RETURNING id::text")
	trx := base.scalar("INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description) VALUES(gen_random_uuid(),'2041-02-01',$1,1000,'Auth') RETURNING id::text", id)
	period := base.scalar("SELECT id::text FROM fiscal_periods WHERE year=2041 AND month=1")
	project := "/projects/AUTH"
	milestone := project + "/milestones/" + base.scalar("SELECT id::text FROM project_milestones WHERE name='Auth Milestone'")
	term := project + "/payment-terms/" + base.scalar("SELECT id::text FROM project_payment_terms WHERE name='Auth Term'")
	var paths []string
	add := func(prefix string, suffixes ...string) {
		for _, suffix := range suffixes {
			paths = append(paths, prefix+suffix)
		}
	}
	for _, prefix := range []string{"/clients", "/vendors"} {
		add(prefix, "/new", "/AUTH", "/AUTH/deactivate", "/AUTHOFF/activate")
	}
	add(project, "", "/complete", "/archive", "/reactivate", "/milestones/new", "/payment-terms/new")
	add("/projects/new", "")
	add(milestone, "", "/start", "/complete", "/reset", "/delete")
	add(term, "", "/delete", "/generate-invoice")
	add("/invoices/AUTH-INV", "", "/send", "/mark-paid", "/cancel", "/delete")
	add("/bills/AUTH-BILL", "", "/mark-paid", "/cancel", "/delete")
	add("/fiscal-periods/"+period, "/close-month", "/file-tax", "/reopen")
	add("", "/invoices/new", "/invoices/pay", "/bills/new", "/bills/approve", "/bills/pay", "/fiscal-periods/generate-year", "/reports/fiscal-closing", "/reports/fiscal-closing/reverse", "/payroll/calculate", "/payroll/approve", "/payroll/post", "/amortization/new", "/amortization/post", "/tax/adjust", "/tax-calendar/complete")
	const adjustment = `{"year":2041,"description":"Auth adjustment","adjustmentCategory":"PERMANENT","adjustmentDirection":"POSITIVE","amount":750000}`
	const payroll = `{"payrollPeriod":"2041-05"}`
	const employee = `{"employeeId":"AUTH","name":"Auth","hireDate":"2026-01-01"}`
	const parser = `{"bankType":"BCA","configName":"Auth","dateColumn":0,"descriptionColumn":1,"dateFormat":"dd/MM/yyyy"}`
	const receipt = `{"merchant":"Auth receipt","amount":1000,"transactionDate":"2041-02-01"}`
	const reject = `{"reason":"Auth reject"}`
	const fiscal = "/api/fiscal-adjustments"
	const bank = "/api/bank-reconciliation/parser-configs"
	const trace = "/api/self-test/trace?year=2041&line=CAPITAL_MOVEMENT&month=0"
	const self = "/api/self-test?year=2041"
	webDraft := "/drafts/api/" + draft
	draftAPI := "/api/drafts/" + draft
	taxWrites := map[string]string{"/api/payroll": payroll, "/api/employees": employee, "/api/salary-components": `{"code":"AUTH","name":"Auth","componentType":"EARNING"}`, fiscal: adjustment, fiscal + "/loss-carryforward": `{"originYear":2041,"originalAmount":1000}`}
	for _, role := range []string{"AUDITOR", "STAFF", "EMPLOYEE"} {
		t.Run("WriteEndpointAuthorizationTest/"+role, func(t *testing.T) {
			f := newFixture(t)
			f.login(role)
			before := f.snapshot()
			for _, path := range paths {
				data := url.Values{"_csrf": {"testcsrf"}, "year": {"2041"}, "name": {"Updated"}, "code": {"AUTHNEW"}, "projectForm": {"1"}, "serviceForm": {"1"}, "billForm": {"1"}, "confirm": {"yes"}, "amount": {"1000"}}
				f.send("POST", path, data.Encode(), 403)
				if f.snapshot() != before {
					t.Fatal("changed state", path)
				}
			}
			f.send("POST", webDraft+"/reject", reject, 403)
			f.send("POST", webDraft+"/approve", fmt.Sprintf(`{"templateId":%q}`, id), 403)
			f.send("DELETE", "/transactions/api/"+trx, "", 403)
			if f.snapshot() != before {
				t.Fatal("changed state")
			}
		})
		t.Run("ApiAuthorizationTest/"+role, func(t *testing.T) {
			f := newFixture(t)
			f.login(role)
			f.device()
			before := f.snapshot()
			for path, body := range taxWrites {
				f.send("POST", path, body, 403)
			}
			for _, path := range []string{bank, "/api/templates", "/api/accounts", "/api/bills", "/api/bills/" + id + "/approve", "/api/bills/" + id + "/mark-paid", draftAPI + "/approve", draftAPI + "/reject", "/api/transactions", "/api/transactions/" + trx + "/post", "/api/transactions/" + trx + "/void"} {
				f.send("POST", path, "{}", 403)
			}
			for _, path := range []string{"/api/templates/" + id, "/api/accounts/" + id, "/api/transactions/" + trx} {
				f.send("PUT", path, "{}", 403)
				f.send("DELETE", path, "", 403)
			}
			f.send("DELETE", "/api/payroll/"+id, "", 403)
			if role != "STAFF" {
				f.send("POST", "/api/drafts/from-text", receipt, 403)
				f.send("PATCH", draftAPI, "{}", 403)
				f.send("POST", "/api/transactions/journal-entry", "{}", 403)
			}
			if f.snapshot() != before {
				t.Fatal("changed state")
			}
			if role == "AUDITOR" {
				for _, path := range []string{"/api/employees", "/api/salary-components", "/api/payroll", fiscal + "?year=2041", "/api/templates", bank, "/api/drafts/templates", "/api/drafts/accounts", "/api/accounts", "/api/bills", self, trace} {
					f.send("GET", path, "", 200)
				}
			}
		})
	}
	t.Run("ApiAuthorizationTest/accountantAndRoleChange", func(t *testing.T) {
		f := newFixture(t)
		f.login("ACCOUNTANT")
		f.device()
		adj := f.json("POST", fiscal, adjustment, 201)["id"]
		if f.scalar("SELECT description FROM fiscal_adjustments WHERE id=$1", adj) != "Auth adjustment" {
			t.Fatal("missing adjustment")
		}
		pay := f.json("POST", "/api/payroll", payroll, 201)["id"].(string)
		f.send("DELETE", "/api/payroll/"+pay, "", 204)
		if f.scalar("SELECT count(*)::text FROM payroll_runs WHERE payroll_period='2041-05'") != "0" {
			t.Fatal("payroll remained")
		}
		before := f.snapshot()
		f.send("POST", "/api/employees", employee, 403)
		f.send("POST", bank, parser, 403)
		f.send("GET", bank, "", 200)
		run("UPDATE user_roles SET role='AUDITOR' WHERE id_user=(SELECT id FROM users WHERE username='auth-ACCOUNTANT')")
		f.send("POST", fiscal, adjustment, 403)
		f.send("GET", fiscal+"?year=2041", "", 200)
		run("UPDATE users SET active=false WHERE username='auth-ACCOUNTANT'")
		f.send("GET", fiscal+"?year=2041", "", 401)
		if f.snapshot() != before {
			t.Fatal("denied request changed data")
		}
	})
	t.Run("ApiAuthorizationTest/serviceScopes", func(t *testing.T) {
		f := newFixture(t)
		f.service("tax-export:read")
		before := f.snapshot()
		for _, path := range []string{"/api/payroll", "/api/employees", fiscal + "?year=2041"} {
			f.send("GET", path, "", 200)
		}
		for path, body := range taxWrites {
			f.send("POST", path, body, 403)
		}
		f.service("transactions:post")
		reads := []string{"/api/drafts/templates", bank, "/api/templates", self}
		for _, path := range reads {
			f.send("GET", path, "", 403)
		}
		f.send("POST", "/api/drafts/from-text", receipt, 403)
		f.send("POST", draftAPI+"/reject", reject, 403)
		f.send("POST", bank, parser, 403)
		f.send("POST", "/api/templates", "{}", 403)
		if f.snapshot() != before {
			t.Fatal("denied request changed data")
		}
		f.service("drafts:create,drafts:read,templates:read,bank-recon:read,self-test:read")
		for _, path := range reads {
			f.send("GET", path, "", 200)
		}
		f.send("POST", "/api/drafts/from-text", receipt, 201)
		f.send("POST", "/api/templates", "{}", 403)
	})
	t.Run("ApiAuthorizationTest/authorizedWrites", func(t *testing.T) {
		f := newFixture(t)
		f.login("ADMIN")
		f.device()
		for _, path := range []string{"/api/employees", "/api/salary-components", fiscal + "/loss-carryforward"} {
			if f.json("POST", path, taxWrites[path], 201)["id"] == nil {
				t.Fatal(path)
			}
		}
		template := `{"templateName":"Auth template","category":"EXPENSE","cashFlowCategory":"OPERATING","templateType":"SIMPLE","lines":[{"accountHint":"A","position":"DEBIT","formula":"amount"},{"accountHint":"B","position":"CREDIT","formula":"amount"}]}`
		created := f.json("POST", "/api/templates", template, 200)
		path := "/api/templates/" + created["id"].(string)
		f.send("PUT", path, strings.Replace(template, "Auth template", "Auth changed", 1), 200)
		f.send("DELETE", path, "", 200)
		f.send("POST", bank, parser, 201)
		if !strings.Contains(f.send("GET", bank, "", 200).Body.String(), "Auth") {
			t.Fatal("parser absent")
		}
		saved := f.json("POST", "/api/drafts/from-text", receipt, 201)
		f.send("POST", "/api/drafts/"+saved["draftId"].(string)+"/reject", reject, 200)
	})
	t.Run("ApiAuthorizationTest/sessionAndCSRF", func(t *testing.T) {
		f := newFixture(t)
		f.login("ADMIN")
		before := f.snapshot()
		f.token = strings.Repeat("0", 64)
		f.send("GET", "/api/templates", "", 401)
		f.token = ""
		f.send("GET", "/api/templates", "", 403)
		f.send("POST", fiscal, adjustment, 403)
		f.csrf = ""
		f.send("POST", fiscal, adjustment, 403)
		f.send("POST", webDraft+"/reject", reject, 403)
		f.send("DELETE", "/transactions/api/"+trx, "", 403)
		if f.snapshot() != before {
			t.Fatal("denied request changed data")
		}
		f.csrf = "testcsrf"
		f.send("POST", webDraft+"/reject", reject, 200)
		f.send("DELETE", "/transactions/api/"+trx, "", 200)
		if f.scalar("SELECT status FROM draft_transactions WHERE id=$1", draft) != "REJECTED" || f.scalar("SELECT count(*)::text FROM transactions WHERE id=$1 AND deleted_at IS NULL", trx) != "0" {
			t.Fatal("draft state")
		}
	})
	if os.Getenv("BROWSER_TESTS") == "1" {
		t.Run("WriteEndpointAuthorizationTest/auditorControls", func(t *testing.T) {
			run("INSERT INTO fiscal_adjustments(year,description,adjustment_category,adjustment_direction,status,source,amount) VALUES(2041,'Auth UI','PERMANENT','POSITIVE','CONFIRMED','MANUAL',750000)")
			srv := httptest.NewServer(base.h)
			defer srv.Close()
			if out, e := exec.CommandContext(t.Context(), "node", "../../browser/authorization.mjs", srv.URL).CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
		})
	}
}
