package web

import (
	"encoding/base64"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/afrimadonidinata/balaka-go/schema"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func TestProfiles(t *testing.T) {
	for _, name := range []string{"dev", "test", "functional"} {
		if !(Config{Profile: name}).development() {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"", "bootstrap", "production", "other", "dev,production"} {
		c := Config{Profile: name}
		for _, key := range []string{"", " ", "bad", "YQ=="} {
			c.Key = key
			if c.guard(t.Context(), nil) == nil {
				t.Fatal(name, key)
			}
		}
	}
}

func TestSetup(t *testing.T) {
	urlDB := os.Getenv("WEB_TEST_URL")
	if urlDB == "" {
		t.Skip("run scripts/test-postgres.sh")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, urlDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Config().ConnConfig.Database != "balaka_web_test" {
		t.Fatal("unexpected database")
	}
	init := func(c *pgxpool.Conn) error { return schema.Initialize(ctx, c.Conn()) }
	if err := db.AcquireFunc(ctx, init); err != nil {
		t.Fatal(err)
	}
	if db.AcquireFunc(ctx, init) == nil {
		t.Fatal("second initialization must fail")
	}
	if err := db.AcquireFunc(ctx, func(c *pgxpool.Conn) error { return schema.UpgradeExisting(ctx, c.Conn()) }); err != nil {
		t.Fatal(err)
	}
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{UploadDir: t.TempDir(), Profile: "production", Key: " " + base64.StdEncoding.EncodeToString(make([]byte, 32)) + " ", Commit: "test123", RequiredRoles: []string{}}
	if _, err := New(ctx, db, cfg); err == nil {
		t.Fatal("unguarded empty database")
	}
	cfg.Setup = true
	checkGuard := func(allowed bool) {
		t.Helper()
		if err := cfg.guard(ctx, db); (err == nil) != allowed {
			t.Fatalf("guard allowed=%t: %v", allowed, err)
		}
	}
	checkGuard(true)
	run("INSERT INTO users(id,username,password,full_name) VALUES('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11','admin','unused','Admin')")
	checkGuard(false)
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.MinCost)
	run("UPDATE users SET id=gen_random_uuid(),password=$1", string(hash))
	checkGuard(false)
	hash, _ = bcrypt.GenerateFromPassword([]byte("non-default"), bcrypt.MinCost)
	run("UPDATE users SET password=$1", string(hash))
	checkGuard(true)
	run("DELETE FROM users")
	disabled, err := New(ctx, db, Config{Profile: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(h http.Handler, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if request(disabled, "/setup").Code != 404 || request(disabled, "/login").Code != 200 {
		t.Fatal("disabled setup")
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if request(h, "/").Header().Get("Location") != "/setup" || request(h, "/setup").Code != 200 || request(h, "/api/missing").Code != 404 {
		t.Fatal("first run routing")
	}
	if submit(h, "../invalid") != 400 {
		t.Fatal("invalid seed pack accepted")
	}
	if res := request(h, "/style.css"); res.Code != 200 || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/css") {
		t.Fatal("setup assets unavailable")
	}
	resetPack := func() {
		run("UPDATE balaka_login_security SET enabled=false,site_key='',secret_enc='',revision=0")
		run("TRUNCATE balaka_aging_adjustments,balaka_aging_cancellations,balaka_setup, users, chart_of_accounts,company_config,journal_templates,salary_components,tax_deadlines,asset_categories,fiscal_periods,product_categories,payroll_runs CASCADE")
	}
	t.Run("LoginSecurity", func(t *testing.T) { resetPack(); checkLoginSecurity(t, db, cfg) })
	t.Run("AutoSetup", func(t *testing.T) { resetPack(); defer resetPack(); checkAutoSetup(t, db, cfg, request, resetPack) })
	t.Run("Remember", func(t *testing.T) { resetPack(); defer resetPack(); checkRemember(t, db, cfg) })
	t.Run("OIDC", func(t *testing.T) { resetPack(); defer resetPack(); oidcIntegration(t, db, cfg) })
	for _, pack := range industries {
		t.Run("annual-"+pack, func(t *testing.T) { resetPack(); annualDemo(t, db, cfg, pack) })
		t.Run("opening-"+pack, func(t *testing.T) { resetPack(); openingDemo(t, db, cfg, pack) })
		t.Run(pack, func(t *testing.T) {
			h, err := New(ctx, db, cfg)
			if err != nil {
				t.Fatal(err)
			}
			resetPack()
			var srv *httptest.Server
			if os.Getenv("BROWSER_TESTS") == "1" {
				srv = httptest.NewServer(h)
				defer srv.Close()
				browser(t, srv.URL, pack, "setup")
			} else {
				results := make(chan int, 2)
				for range 2 {
					go func() { results <- submit(h, pack) }()
				}
				for range 2 {
					if status := <-results; status != 303 {
						t.Errorf("setup returned %d", status)
					}
				}
			}
			var name, email, role, pass, industry, ar, ap, out, in string
			var count int
			err = db.QueryRow(ctx, `SELECT full_name,email,role,password,industry,a.account_code,b.account_code,coalesce(o.account_code,''),coalesce(i.account_code,''),(SELECT count(*) FROM users)
 FROM users u JOIN user_roles r ON r.id_user=u.id CROSS JOIN company_config c
 JOIN chart_of_accounts a ON c.id_receivable_account=a.id JOIN chart_of_accounts b ON c.id_payable_account=b.id
 LEFT JOIN chart_of_accounts o ON c.id_output_tax_account=o.id LEFT JOIN chart_of_accounts i ON c.id_input_tax_account=i.id
 WHERE u.active AND username='wizard'`).Scan(&name, &email, &role, &pass, &industry, &ar, &ap, &out, &in, &count)
			if err != nil {
				t.Fatal(err)
			}
			if count != 1 || name != "Wizard Admin" || email != "wizard@example.test" || role != "ADMIN" || bcrypt.CompareHashAndPassword([]byte(pass), []byte("wizardpass123")) != nil {
				t.Fatal("incorrect admin")
			}
			t.Run("SeedPackFiscalAccountsTest", func(t *testing.T) { checkFiscalSeed(t, &authFixture{t: t, db: db}, pack) })
			payable := "2.1.01"
			if pack == "coffee-shop" || pack == "online-seller" {
				payable = "2.1.02"
			}
			tax := "2.1.031.1.25"
			if pack == "campus" {
				tax = ""
			}
			if industry != pack || ar != "1.1.10" || ap != payable || out+in != tax {
				t.Fatal("posting accounts", industry, ar, ap, out, in)
			}
			if err := (Config{Profile: "production", Key: cfg.Key}).guard(ctx, db); err != nil {
				t.Fatal("initialized app cannot restart", err)
			}
			if submit(h, pack) != 303 {
				t.Fatal("repeat setup submission")
			}
			if request(h, "/setup").Header().Get("Location") != "/login" {
				t.Fatal("setup still enabled")
			}
			if pack == "it-service" {
				t.Run("DraftTransactionServiceIntegrationTest", func(t *testing.T) { checkDraftIntegration(t, db) })
				t.Run("InvoiceServiceTest", func(t *testing.T) { checkInvoiceService(t, db) })
				t.Run("ClientServiceTest", func(t *testing.T) { checkClientService(t, db) })
				t.Run("ProjectMilestoneServiceTest", func(t *testing.T) { checkMilestones(t, db) })
				t.Run("ProjectServiceTest", func(t *testing.T) { checkProjects(t, db) })
				t.Run("JournalTemplateServiceTest", func(t *testing.T) { checkJournalTemplates(t, db) })
				t.Run("UserTemplatePreferenceServiceTest", func(t *testing.T) { checkTemplatePreferences(t, db) })
				t.Run("ProjectProfitabilityServiceTest", func(t *testing.T) { checkProfitability(t, db) })
			}
			template := map[string]string{"it-service": "Pendapatan Jasa Konsultasi", "coffee-shop": "Pembelian Bahan Baku - Tunai", "online-seller": "Penjualan Shopee"}[pack]
			if template != "" {
				var found bool
				if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM journal_templates WHERE template_name=$1 AND is_current_version)", template).Scan(&found); err != nil || !found {
					t.Fatal(template, err)
				}
			}
			if srv != nil {
				if pack == "coffee-shop" {
					nik, e := security.Seal(cfg.Key, "3212345678901210")
					if e != nil {
						t.Fatal(e)
					}
					_, e = db.Exec(ctx, "INSERT INTO employees(employee_id,name,hire_date,nik_ktp,npwp,bank_account_number) VALUES('PRIV1','Test Subject',current_date,$1,'01123456789000','551234599')", nik)
					if e != nil {
						t.Fatal(e)
					}
					run("WITH pay AS (INSERT INTO payroll_runs(payroll_period,period_start,period_end) VALUES ('2026-11','2026-11-01','2026-11-30') RETURNING id) INSERT INTO payroll_details(id_payroll_run,id_employee) SELECT pay.id,e.id FROM pay,employees e WHERE employee_id='PRIV1'")
					if out, e := exec.CommandContext(t.Context(), "node", "../../browser/privacy.mjs", srv.URL).CombinedOutput(); e != nil {
						t.Fatal(e, string(out))
					}
					var ok bool
					if e = db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM payroll_details WHERE id_employee=employees.id) AND NOT active AND nik_ktp IS NULL AND npwp IS NULL AND bank_account_number IS NULL AND (SELECT count(DISTINCT event_type) FROM security_audit_logs WHERE event_type IN ('DATA_EXPORT','USER_DELETE') AND details LIKE '%'||employees.id::text)=2 FROM employees WHERE employee_id='PRIV1'`).Scan(&ok); e != nil || !ok {
						t.Fatal("privacy audit or anonymization", e)
					}
					files, e := os.ReadDir(cfg.UploadDir)
					if e != nil || len(files) != 1 {
						t.Fatal("logo file", e)
					}
					raw, e := os.ReadFile(filepath.Join(cfg.UploadDir, files[0].Name()))
					if e != nil || !strings.HasPrefix(string(raw), "ENCF\x01") || strings.Contains(string(raw), "IHDR") {
						t.Fatal("unencrypted logo", e)
					}
				}
				if pack == "online-seller" {
					run("WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required) SELECT gen_random_uuid(),'reviewer',password,'Reviewer',false FROM users WHERE username='wizard' RETURNING id) INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'CONSULTANT' FROM u")
					replayTelegram(t, db)
					// Keep the multi-module browser journey from sharing the setup
					// scenarios' per-client rate limit. Both use the same database.
					operationsHandler, err := New(ctx, db, cfg)
					if err != nil {
						t.Fatal(err)
					}
					operationsServer := httptest.NewServer(operationsHandler)
					defer operationsServer.Close()
					if out, e := exec.CommandContext(t.Context(), "node", "../../browser/operations.mjs", operationsServer.URL).CombinedOutput(); e != nil {
						t.Fatal(e, string(out))
					}
					seedAging(run)
					agingHandler, err := New(ctx, db, cfg)
					if err != nil {
						t.Fatal(err)
					}
					agingServer := httptest.NewServer(agingHandler)
					defer agingServer.Close()
					if out, e := exec.CommandContext(t.Context(), "node", "../../browser/aging.mjs", agingServer.URL).CombinedOutput(); e != nil {
						t.Fatal(e, string(out))
					}
					checkPaymentTracking(t, db, agingServer.URL)
					checkStatementService(t, db)
					seedStatements(run)
					if out, e := exec.CommandContext(t.Context(), "node", "../../browser/statements.mjs", agingServer.URL).CombinedOutput(); e != nil {
						t.Fatal(e, string(out))
					}
					for range 2 {
						if err := RunPayroll(ctx, db, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)); err != nil {
							t.Fatal(err)
						}
					}
					var runs int
					if err := db.QueryRow(ctx, "SELECT count(*) FROM payroll_runs WHERE payroll_period='2026-03' AND status='CALCULATED'").Scan(&runs); err != nil || runs != 1 {
						t.Fatal("scheduled payroll", runs, err)
					}
				}
				if pack == "it-service" {
					run("INSERT INTO merchant_mappings(merchant_pattern,match_type,id_template) SELECT 'demo','EXACT',id FROM journal_templates WHERE template_name='Pendapatan Jasa Training' AND is_current_version")
					if out, err := exec.CommandContext(t.Context(), "node", "../../browser/api.mjs", srv.URL).CombinedOutput(); err != nil {
						t.Fatal(err, string(out))
					}
					var matched bool
					if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM merchant_mappings m JOIN draft_transactions d ON d.id_merchant_mapping=m.id WHERE merchant_pattern='demo' AND match_count=1 AND last_used_at IS NOT NULL)").Scan(&matched); err != nil || !matched {
						t.Fatal("merchant suggestion", err)
					}
					var count int
					if err := db.QueryRow(ctx, `SELECT count(*) FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN chart_of_accounts a ON a.id=j.id_account WHERE t.status='POSTED' AND t.closing_entry AND ((reference_number='CLOSING-2024-01' AND ((account_code='4.1.01' AND debit_amount=50000000) OR (account_code='3.2.02' AND credit_amount=50000000))) OR (reference_number='CLOSING-2024-02' AND ((account_code='5.1.07' AND credit_amount=12000000) OR (account_code='3.2.02' AND debit_amount=12000000))) OR (reference_number='CLOSING-2024-03' AND ((account_code='3.2.02' AND debit_amount=38000000) OR (account_code='3.2.01' AND credit_amount=38000000))))`).Scan(&count); err != nil || count != 6 {
						t.Fatal("closing lines", count, err)
					}
					if err := db.QueryRow(ctx, "SELECT count(*) FROM transactions WHERE description='Year-end closing entry'").Scan(&count); err != nil || count != 1 {
						t.Fatal("unbalanced or duplicate journal persisted", err, count)
					}
					checkLifecycle(t, db, cfg)
					t.Run("ServiceClientProjectTest", func(t *testing.T) { checkServiceClientProjects(t, db, cfg) })
					t.Run("ProjectControllerFunctionalTest", func(t *testing.T) { checkProjectController(t, db, cfg) })
					t.Run("MilestoneControllerFunctionalTest", func(t *testing.T) { checkMilestoneController(t, db, cfg) })
					t.Run("JournalTemplateControllerFunctionalTest", func(t *testing.T) { checkTemplateController(t, db, cfg) })
					t.Run("PaymentTerms", func(t *testing.T) { checkPaymentTerms(t, db, cfg) })
					checkInvoiceController(t, db, cfg)
					checkServiceInvoice(t, db, cfg)
					t.Run("BillControllerFunctionalTest", func(t *testing.T) { checkBillController(t, db, cfg) })
					t.Run("BillApiTest", func(t *testing.T) { checkBillAPI(t, db, cfg) })
					t.Run("VendorControllerFunctionalTest", func(t *testing.T) { checkVendors(t, db, cfg) })
					t.Run("ClientControllerFunctionalTest", func(t *testing.T) { checkClients(t, db, cfg) })
				}
				if pack == "campus" {
					browser(t, srv.URL, pack, "accounts")
				}

				run("UPDATE company_config SET id_receivable_account=NULL,id_payable_account=NULL")
				browser(t, srv.URL, pack, "missing")
				run("UPDATE company_config SET id_receivable_account=(SELECT id FROM chart_of_accounts WHERE account_code='1.1.10')")
				browser(t, srv.URL, pack, "payable")
				run("UPDATE user_roles SET role='STAFF'")
				browser(t, srv.URL, pack, "denied")
				run("UPDATE user_roles SET role='ADMIN' WHERE id_user=(SELECT id FROM users WHERE username='wizard')")
				if pack == "campus" {
					testRecovery(t, db, cfg)
					browserRecovery(t, db, cfg)
					browserMFA(t, db, cfg)
					optionalFactor(t, db, cfg)
				}
			}
		})
	}
	if os.Getenv("BROWSER_TESTS") == "1" {
		t.Run("DraftTransactionControllerFunctionalTest", func(t *testing.T) { resetPack(); checkDraftBrowser(t, db, cfg) })
		t.Run("TransactionPersistenceTest", func(t *testing.T) { resetPack(); checkTransactionPersistence(t, db, cfg) })
		t.Run("TransactionTagAssignmentTest", func(t *testing.T) { resetPack(); checkTransactionTags(t, db, cfg, "assign") })
		t.Run("TransactionTagFilterTest", func(t *testing.T) { resetPack(); checkTransactionTags(t, db, cfg, "filter") })
		t.Run("TagReportTest", func(t *testing.T) { resetPack(); checkTagReport(t, db, cfg) })
		t.Run("JournalEntryControllerFunctionalTest", func(t *testing.T) { resetPack(); checkJournalController(t, db, cfg) })
		t.Run("JournalEntryUiTest", func(t *testing.T) { resetPack(); checkJournalUI(t, db, cfg) })
		t.Run("JournalEntryPersistenceTest", func(t *testing.T) { resetPack(); checkEntryPersistence(t, db, cfg) })
		t.Run("Turnstile", func(t *testing.T) { resetPack(); checkTurnstile(t, db, cfg) })
		t.Run("Layout", func(t *testing.T) { resetPack(); checkLayout(t, db, cfg) })
		t.Run("QuickTransactionTest", func(t *testing.T) { resetPack(); checkQuickTransaction(t, db, cfg) })
		t.Run("TagTypeCrudTest", func(t *testing.T) { resetPack(); checkTagCRUD(t, db, cfg, "types") })
		t.Run("TagCrudTest", func(t *testing.T) { resetPack(); checkTagCRUD(t, db, cfg, "tags") })
	}
	t.Run("TaxCredit", func(t *testing.T) { resetPack(); checkTaxCredit(t, journalFixture(t, db, cfg)) })
	t.Run("HistoricalPayroll", func(t *testing.T) { resetPack(); checkHistoricalPayroll(t, journalFixture(t, db, cfg)) })
	t.Run("ComparativeStatements", func(t *testing.T) { resetPack(); checkComparative(t, journalFixture(t, db, cfg)) })
	t.Run("AccrualSettlement", func(t *testing.T) { resetPack(); checkSettlements(t, journalFixture(t, db, cfg), run) })
	t.Run("HistoricalAging", func(t *testing.T) { resetPack(); checkAgingHistory(t, journalFixture(t, db, cfg), run) })
	t.Run("TransactionServiceTest", func(t *testing.T) {
		resetPack()
		if submit(h, "it-service") != 303 {
			t.Fatal("setup")
		}
		checkTransactionService(t, db)
	})
	t.Run("JournalEntryApiTest", func(t *testing.T) { resetPack(); checkEntryAPI(t, db, cfg) })
	if os.Getenv("BROWSER_TESTS") == "1" {
		t.Run("ChartOfAccountsTest", func(t *testing.T) {
			resetPack()
			f := journalFixture(t, db, cfg)
			run(`WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'chart-audit',password,'Chart Auditor',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'AUDITOR' FROM u`)
			srv := httptest.NewServer(f.h)
			defer srv.Close()
			if out, err := exec.CommandContext(t.Context(), "node", "../../browser/chart.mjs", srv.URL).CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
		})
	}
	t.Run("ChartOfAccountServiceTest", func(t *testing.T) { resetPack(); checkChartService(t, db, cfg) })
	t.Run("JournalEntryServiceTest", func(t *testing.T) { resetPack(); checkJournalService(t, db, cfg) })
	t.Run("JournalEntryServiceIntegrationTest", func(t *testing.T) { resetPack(); checkJournalIntegration(t, db, cfg) })
	t.Run("TransactionControllerTest", func(t *testing.T) { resetPack(); checkTransactionController(t, db, cfg) })
	t.Run("DraftTransactionServiceTest", func(t *testing.T) { checkDraftService(t, db) })
	t.Run("Authorization", func(t *testing.T) { resetPack(); checkAuthorization(t, db, cfg) })
	if os.Getenv("TEST_MINIO") != "" {
		for _, driver := range []string{"s3", "gcs"} {
			t.Run("RemoteStorage-"+driver, func(t *testing.T) { resetPack(); remoteStorage(t, db, cfg, driver) })
		}
	}
}

func submit(h http.Handler, pack string) int {
	values := url.Values{"_csrf": {"x"}, "username": {"wizard"}, "fullName": {"Wizard Admin"}, "email": {"wizard@example.test"}, "password": {"wizardpass123"}, "industryPack": {pack}}
	r := httptest.NewRequest("POST", "/setup", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: "csrf", Value: "x"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func browser(t *testing.T, base, pack, mode string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "node", "../../browser/setup.mjs", base, pack, mode)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %s %v", mode, out, err)
	}
}
