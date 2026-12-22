package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func journalFixture(t *testing.T, db *pgxpool.Pool, cfg Config) *authFixture {
	h, err := New(t.Context(), db, cfg)
	if err != nil || submit(h, "it-service") != 303 {
		t.Fatal("setup", err)
	}
	return &authFixture{t: t, db: db, h: h, csrf: "testcsrf"}
}

func checkEntryAPI(t *testing.T, db *pgxpool.Pool, cfg Config) {
	f := journalFixture(t, db, cfg)
	for _, c := range f.send("POST", "/login", "_csrf=testcsrf&username=wizard&password=wizardpass123", 303).Result().Cookies() {
		if c.Name == "sid" {
			f.sid = c.Value
		}
	}
	f.device()
	const root = "/api/transactions/"
	account := func(code string) string {
		return f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code)
	}
	bank, revenue, phone, header := account("1.1.02"), account("4.1.02"), account("5.1.06"), account("1.1")
	lineFor := func(id string, d, c int) obj { return obj{"accountId": id, "debit": d, "credit": c} }
	pair := func(amount int) []obj { return []obj{lineFor(bank, amount, 0), lineFor(revenue, 0, amount)} }
	create := func(name, category string, lines []obj, status int) string {
		t.Helper()
		raw, err := json.Marshal(obj{"transactionDate": "2057-12-31", "description": name, "category": category, "lines": lines})
		if err != nil {
			t.Fatal(err)
		}
		result := f.json("POST", root+"journal-entry", string(raw), status)
		if status != 201 {
			return ""
		}
		id := result["transactionId"].(string)
		total := 0
		for i, l := range lines {
			total += l["debit"].(int)
			if f.scalar(`SELECT count(*)::text FROM journal_entries WHERE id_transaction=$1 AND line_order=$2 AND id_account=$3 AND debit_amount=$4 AND credit_amount=$5 AND journal_number IS NULL`, id, i+1, l["accountId"], l["debit"], l["credit"]) != "1" {
				t.Fatal("draft line", i)
			}
		}
		if result["status"] != "DRAFT" || result["description"] != name || result["amount"] != float64(total) || f.scalar(`SELECT count(*)::text FROM transactions WHERE id=$1 AND transaction_date='2057-12-31' AND transaction_number IS NULL AND closing_entry=$2 AND notes=$3 AND (SELECT count(*) FROM journal_entries WHERE id_transaction=$1)=$4`, id, category == "CLOSING", category, len(lines)) != "1" {
			t.Fatal(result)
		}
		return id
	}
	create("Year-end closing entry", "", pair(1000000), 201)
	create("Multi-line closing journal", "", []obj{lineFor(bank, 500000, 0), lineFor(phone, 500000, 0), lineFor(revenue, 0, 700000), lineFor(revenue, 0, 300000)}, 201)
	create("Closing accrued expenses", "CLOSING", pair(250000), 201)
	lines := []obj{lineFor(phone, 100000, 0), lineFor(revenue, 0, 200000), lineFor(bank, 300000, 0), lineFor(revenue, 0, 50000), lineFor(bank, 150000, 0), lineFor(revenue, 0, 300000)}
	id := create("Adjusting entry", "", lines, 201)
	for _, q := range []string{`UPDATE journal_entries SET journal_number='moved-'||id WHERE id_transaction=$1 AND line_order<=3`, `UPDATE journal_entries SET journal_number=NULL WHERE id_transaction=$1 AND line_order<=3`} {
		result, err := db.Exec(t.Context(), q, id)
		if err != nil || result.RowsAffected() != 3 {
			t.Fatal(result, err)
		}
	}
	preview := f.json("GET", root+id+"/journal-preview", "", 200)
	posted := f.json("POST", root+id+"/post", "{}", 200)
	num := f.scalar("SELECT transaction_number FROM transactions WHERE id=$1", id)
	if posted["status"] != "POSTED" || posted["transactionNumber"] != num || !regexp.MustCompile(`^TRX-2057-[0-9]{4}$`).MatchString(num) {
		t.Fatal(posted)
	}
	prefix := f.scalar("SELECT left(journal_number,-3) FROM journal_entries WHERE id_transaction=$1 AND line_order=1", id)
	if !regexp.MustCompile(`^JE-2057-[0-9]{4}$`).MatchString(prefix) {
		t.Fatal(prefix)
	}
	for _, entries := range [][]any{preview["entries"].([]any), posted["journalEntries"].([]any)} {
		if len(entries) != 6 {
			t.Fatal(entries)
		}
		for i, item := range entries {
			row := item.(map[string]any)
			l := lines[i]
			if row["accountCode"] != f.scalar("SELECT account_code FROM chart_of_accounts WHERE id=$1", l["accountId"]) || row["debitAmount"] != float64(l["debit"].(int)) || row["creditAmount"] != float64(l["credit"].(int)) {
				t.Fatal(i, row)
			}
		}
	}
	for i, item := range posted["journalEntries"].([]any) {
		want := fmt.Sprintf("%s-%02d", prefix, i+1)
		if item.(map[string]any)["journalNumber"] != want || f.scalar("SELECT journal_number FROM journal_entries WHERE id_transaction=$1 AND line_order=$2", id, i+1) != want {
			t.Fatal(item)
		}
	}
	f.send("POST", root+id+"/post", "{}", 409)
	id = create("Opening balance entry", "", pair(2000000), 201)
	preview = f.json("GET", root+id+"/journal-preview", "", 200)
	if preview["valid"] != true || len(preview["entries"].([]any)) != 2 || preview["totalDebit"] != float64(2000000) || preview["totalCredit"] != float64(2000000) {
		t.Fatal(preview)
	}
	debit, credit := pair(1000000)[0], pair(1000000)[1]
	count := func() string {
		return f.scalar(`SELECT concat(count(*),'/',(SELECT count(*) FROM journal_entries)) FROM transactions`)
	}
	before := count()
	for i, bad := range [][]obj{{debit, lineFor(revenue, 0, 500000)}, {lineFor(bank, 1000000, 500000), lineFor(revenue, 0, 500000)}, pair(0), {debit}, {lineFor(header, 1000000, 0), credit}, {lineFor("00000000-0000-4000-8000-000000000000", 1000000, 0), credit}} {
		create("Rejected entry", "", bad, 400)
		if count() != before {
			t.Fatal("rejected entry persisted", i)
		}
	}
}

func checkEntryPersistence(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	f := journalFixture(t, db, cfg)
	id := f.scalar(`INSERT INTO transactions(id,transaction_number,transaction_date,id_journal_template,amount,description,status,posted_at,created_by)
 SELECT gen_random_uuid(),'SVC-TRX-002','2024-01-01',id,196200000,'Seed','POSTED',now(),'wizard' FROM journal_templates WHERE template_name='Jurnal Manual' RETURNING id::text`)
	_, err := db.Exec(ctx, `INSERT INTO journal_entries(id,id_transaction,id_account,journal_number,line_order,debit_amount,credit_amount,posted_at,created_by)
 SELECT gen_random_uuid(),$1,a.id,n.num,n.ord,n.d,n.c,now(),'wizard' FROM (VALUES('1.1.02','JRN-SVC-002-D',1,196200000,0),('4.1.02','JRN-SVC-002-C',2,0,196200000)) n(code,num,ord,d,c) JOIN chart_of_accounts a ON a.account_code=n.code`, id)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := journalLines(ctx, db, id, "", "")
	if err != nil || len(lines) != 2 {
		t.Fatal(lines, err)
	}
	for i, num := range []string{"JRN-SVC-002-D", "JRN-SVC-002-C"} {
		if lines[i]["journalNumber"] != num {
			t.Fatal(lines)
		}
		for _, key := range [][2]string{{lines[i]["id"].(string), ""}, {"", num}} {
			rows, e := journalLines(ctx, db, "", key[0], key[1])
			if e != nil || len(rows) != 1 || rows[0]["journalNumber"] != num || rows[0]["transactionId"] != id || rows[0]["accountCode"] != []string{"1.1.02", "4.1.02"}[i] || rows[0]["debitAmount"] != float64((1-i)*196200000) || rows[0]["creditAmount"] != float64(i*196200000) {
				t.Fatal(rows, e)
			}
		}
	}
	const missing = "00000000-0000-4000-8000-000000000000"
	for _, key := range [][2]string{{missing, ""}, {"", "JE-9999-9999"}} {
		if _, e := journalLines(ctx, db, "", key[0], key[1]); !errors.Is(e, pgx.ErrNoRows) {
			t.Fatal(e)
		}
	}
	if rows, e := journalLines(ctx, db, missing, "", ""); e != nil || len(rows) != 0 {
		t.Fatal(rows, e)
	}
	srv := httptest.NewServer(f.h)
	defer srv.Close()
	raw := f.scalar(`SELECT json_object_agg(account_code,id)::text FROM chart_of_accounts WHERE account_code IN ('1.1.02','4.1.02','5.1.06')`)
	if out, err := exec.CommandContext(ctx, "node", "../../browser/journal_persistence.mjs", srv.URL, raw).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
