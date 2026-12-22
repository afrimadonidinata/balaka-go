package web

import (
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkQuickTransaction(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	f := authFixture{db: db, t: t}
	_, e = db.Exec(ctx, `WITH templates AS (
 INSERT INTO journal_templates(id,template_name,category,cash_flow_category,usage_count,last_used_at)
 SELECT gen_random_uuid(),CASE i WHEN 1 THEN 'Cepat Tetap' WHEN 2 THEN 'Cepat Bank' ELSE 'Cepat '||i END,
 'EXPENSE','OPERATING',10001-i,timestamp '2099-08-05 14:31' - i * interval '1 minute' + CASE WHEN i=8 THEN interval '5 minutes 30 seconds' ELSE interval '0 seconds' END
 FROM generate_series(1,8) i RETURNING id,template_name)
 INSERT INTO journal_template_lines(id,id_journal_template,line_order,position,id_account,account_hint)
 SELECT gen_random_uuid(),t.id,n,CASE WHEN n=1 THEN 'DEBIT' ELSE 'CREDIT' END,a.id,
 CASE WHEN a.id IS NULL THEN 'BANK' END
 FROM templates t CROSS JOIN generate_series(1,2) n
 LEFT JOIN chart_of_accounts a ON a.account_code=CASE WHEN n=1 THEN '5.1.07' WHEN t.template_name!='Cepat Bank' THEN '1.1.02' END`)
	if e != nil {
		t.Fatal(e)
	}
	raw := f.scalar(`SELECT json_build_object('ids',json_agg(id ORDER BY usage_count DESC),
 'bank',(SELECT id FROM chart_of_accounts WHERE account_code='1.1.03'),
 'line',(SELECT l.id FROM journal_template_lines l JOIN journal_templates j ON j.id=l.id_journal_template WHERE j.template_name='Cepat Bank' AND l.account_hint='BANK'))::text
 FROM journal_templates WHERE template_name LIKE 'Cepat %'`)
	out, err := exec.CommandContext(ctx, "node", "../../browser/quick_transaction.mjs", srv.URL, raw, time.Now().Format(time.DateOnly)).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	got := f.scalar(`SELECT string_agg(concat_ws('/',t.id,t.description,t.status,t.transaction_date,t.amount::bigint,j.template_name,a.account_code),',' ORDER BY t.transaction_date)
 FROM transactions t JOIN journal_templates j ON j.id=t.id_journal_template
 LEFT JOIN transaction_account_mappings m ON m.id_transaction=t.id
 LEFT JOIN chart_of_accounts a ON a.id=m.id_account`)
	var ids []string
	if err = json.Unmarshal(out, &ids); err != nil || len(ids) != 2 {
		t.Fatalf("draft IDs %s", out)
	}
	want := ids[0] + "/Transaksi cepat/DRAFT/2098-02-10/7500000/Cepat Tetap," + ids[1] + "/Transaksi cepat bank/DRAFT/2098-02-11/250000/Cepat Bank/1.1.03"
	if got != want {
		t.Fatalf("drafts %q, want %q", got, want)
	}
}
