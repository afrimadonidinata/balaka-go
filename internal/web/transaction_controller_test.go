package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTransactionController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	h, e := New(t.Context(), db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	f := &authFixture{h: h, db: db, t: t, csrf: "testcsrf"}
	login := f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303)
	for _, c := range login.Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	const root = "/transactions"
	const api = root + "/api"
	const name = "Pendapatan Jasa Konsultasi"
	tpl := f.scalar("SELECT id::text FROM journal_templates WHERE template_name=$1 AND is_current_version", name)
	bank := f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code='1.1.02'")
	line := f.scalar("SELECT id::text FROM journal_template_lines WHERE id_journal_template=$1 AND account_hint='BANK'", tpl)
	today := time.Now().Format(time.DateOnly)
	create := func(description, date string, mapped bool) string {
		t.Helper()
		dto := obj{"transactionDate": date, "templateId": tpl, "description": description, "amount": 5000000, "referenceNumber": "REF-API-001"}
		if mapped {
			dto["accountMappings"] = obj{line: bank}
		}
		raw, _ := json.Marshal(dto)
		row := f.json("POST", api, string(raw), 200)
		if row["description"] != description || row["status"] != "DRAFT" {
			t.Fatal(row)
		}
		return row["id"].(string)
	}
	draft := create("API test transaction", today, false)
	posted := create("Jasa konsultasi", "2024-03-14", true)
	other := create("Lainnya", "2023-01-01", true)
	if f.json("POST", api+"/"+posted+"/post", "", 200)["status"] != "POSTED" {
		t.Fatal("post")
	}
	if f.scalar("SELECT (sum(debit_amount)=5000000 AND sum(credit_amount)=5000000)::text FROM journal_entries WHERE id_transaction=$1", posted) != "true" {
		t.Fatal("unbalanced")
	}
	check := func(path string, values ...string) {
		t.Helper()
		body := f.send("GET", root+path, "", 200).Body.String()
		for _, v := range values {
			if !strings.Contains(body, v) {
				t.Fatalf("%s missing %q: %.450s", path, v, body)
			}
		}
	}
	check("", "2 draf", "Jasa konsultasi", "API test transaction", "Lainnya", name)
	for _, tc := range []struct {
		q string
		n int
	}{
		{"?status=POSTED", 1}, {"?category=INCOME", 3}, {"?search=konsultasi", 1}, {"?startDate=2024-01-01&endDate=2024-12-31", 1}, {"?projectCode=NONEXISTENT", 3}, {"?size=2&page=1", 1},
	} {
		body := f.send("GET", root+tc.q, "", 200).Body.String()
		if strings.Count(body, "<article>") != tc.n {
			t.Fatalf("%s: %s", tc.q, body)
		}
	}
	req := httptest.NewRequest("GET", root+"?status=POSTED", nil)
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: "sid", Value: f.sid, Secure: true, HttpOnly: true})
	req.AddCookie(&http.Cookie{Name: "csrf", Value: f.csrf, Secure: true, HttpOnly: true})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Jasa konsultasi") || strings.Contains(w.Body.String(), "<html") {
		t.Fatal(w.Body.String())
	}
	check("/"+posted, `id="total-debit">Rp 5.000.000`, `id="total-credit">Rp 5.000.000`)
	check("/"+posted+"?created=true", "Transaksi berhasil dibuat")
	check("/new", "Transaksi Baru", tpl)
	check("/new?templateId="+tpl, "Template: "+name)
	check("/"+draft+"/edit", "Edit Transaksi", "API test transaction")
	check("/"+posted+"/void", "Batalkan transaksi", "Jasa konsultasi")
	for _, path := range []string{posted + "/edit", draft + "/void"} {
		if f.send("GET", root+"/"+path, "", 303).Header().Get("Location") != root+"/"+strings.Split(path, "/")[0] {
			t.Fatal(path)
		}
	}
	for _, tc := range []struct {
		q  string
		n  int
		id string
	}{{"", 3, ""}, {"?status=POSTED&startDate=2024-01-01&endDate=2024-12-31", 1, posted}, {"/search?q=test", 1, draft}} {
		rows := f.json("GET", api+tc.q, "", 200)["content"].([]any)
		if len(rows) != tc.n || tc.id != "" && rows[0].(obj)["id"] != tc.id {
			t.Fatal(tc.q, rows)
		}
	}
	if f.json("GET", api+"/"+posted, "", 200)["id"] != posted {
		t.Fatal("detail")
	}
	check("/preview?templateId="+tpl+"&amount=5000000", "5000000", "DEBIT", "CREDIT")
	check("/quick/templates", name)
	check("/quick/form?templateId="+tpl, name, bank, line, "projectId")
	check("/templates/search?q=Konsultasi", name)
	check("/templates/search", "Template terbaru")
	form := url.Values{"_csrf": {f.csrf}, "templateId": {tpl}, "amount": {"5000000"}, "description": {"Quick transaction test"}}
	before := f.snapshot()
	f.send("POST", root+"/quick", form.Encode(), 400)
	form.Set("transactionDate", today)
	form.Set("description", "Quick transaction with extras")
	form.Set("referenceNumber", "REF-QUICK-001")
	form.Set("notes", "Test notes")
	f.send("POST", root+"/quick", form.Encode(), 400)
	if before != f.snapshot() {
		t.Fatal("incomplete quick entry changed ledger")
	}
	form.Set(line, bank)
	loc := f.send("POST", root+"/quick", form.Encode(), 303).Header().Get("Location")
	if !strings.HasPrefix(loc, root+"/") || f.scalar("SELECT notes FROM transactions WHERE reference_number='REF-QUICK-001'") != "Test notes" {
		t.Fatal(loc)
	}
	f.send("DELETE", api+"/"+draft, "", 200)
	f.send("DELETE", root+"/"+other, "", 200)
	if f.scalar("SELECT count(*)::text FROM transactions WHERE id IN ($1,$2) AND deleted_at IS NOT NULL", draft, other) != "2" {
		t.Fatal("delete")
	}
	f.csrf = ""
	f.send("POST", api+"/"+posted+"/void", `{"reason":"INPUT_ERROR"}`, 403)
	f.csrf = "testcsrf"
	if f.json("POST", api+"/"+posted+"/void", `{"reason":"INPUT_ERROR","notes":"Test void via API"}`, 200)["status"] != "VOID" {
		t.Fatal("void")
	}
	if f.scalar("SELECT count(*)::text FROM journal_entries WHERE id_transaction=$1 AND voided_at IS NOT NULL", posted) != "2" {
		t.Fatal("journal void")
	}
	second := create("Form void", today, true)
	f.send("POST", api+"/"+second+"/post", "", 200)
	f.send("POST", root+"/"+second+"/void", "_csrf=testcsrf&reason=DUPLICATE", 303)
	if f.scalar("SELECT status FROM transactions WHERE id=$1", second) != "VOID" {
		t.Fatal("form void")
	}
	edit := create("Edit mapping", today, false)
	payload, _ := json.Marshal(obj{"description": "Mapping changed", "amount": 650000, "accountMappings": obj{line: bank}})
	f.csrf = ""
	f.send("PUT", api+"/"+edit, string(payload), 403)
	f.csrf = "testcsrf"
	f.send("PUT", api+"/"+edit, string(payload), 200)
	if f.scalar("SELECT id_account::text FROM transaction_account_mappings WHERE id_transaction=$1", edit) != bank {
		t.Fatal("account mapping")
	}
	f.send("POST", root+"/"+edit+"/post", "", 200)
	if f.scalar("SELECT status FROM transactions WHERE id=$1", edit) != "POSTED" {
		t.Fatal("session post")
	}
}
