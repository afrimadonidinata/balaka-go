package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTransactionTags(t *testing.T, db *pgxpool.Pool, cfg Config, phase string) {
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
	group := f.scalar(`INSERT INTO tag_types(id,code,name) VALUES(gen_random_uuid(),$1,$2) RETURNING id::text`, "DP-"+phase, "Departemen "+phase)
	_, e = db.Exec(ctx, `INSERT INTO tags(id,id_tag_type,code,name,active) VALUES
 (gen_random_uuid(),$1,'FIN','Finance',true),(gen_random_uuid(),$1,'MKT','Marketing',true),(gen_random_uuid(),$1,'OLD','Arsip',false)`, group)
	if e != nil {
		t.Fatal(e)
	}
	run := func(step string) {
		t.Helper()
		raw := f.scalar(`SELECT json_build_object('templateId',j.id,'line',l.id,
 'bank',(SELECT id FROM chart_of_accounts WHERE account_code='1.1.02'),
 'tags',(SELECT json_object_agg(code,id) FROM tags WHERE id_tag_type=$1),
 'id',(SELECT id FROM transactions WHERE description='Transaksi berlabel'))::text
 FROM journal_templates j JOIN journal_template_lines l ON l.id_journal_template=j.id
 WHERE j.template_name='Bayar Beban Listrik' AND j.is_current_version AND l.account_hint='BANK'`, group)
		if out, err := exec.CommandContext(ctx, "node", "../../browser/transaction_tags.mjs", srv.URL, step, raw).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", step, err, out)
		}
	}
	run(phase)
	if phase == "filter" {
		return
	}
	check := func(description, want string) {
		t.Helper()
		got := f.scalar(`SELECT coalesce(string_agg(a.code,',' ORDER BY a.code),'') FROM transactions t
 LEFT JOIN transaction_tags b ON b.id_transaction=t.id LEFT JOIN tags a ON a.id=b.id_tag
 WHERE t.description=$1 AND t.status='DRAFT' AND EXISTS (
 SELECT FROM transaction_account_mappings m JOIN chart_of_accounts c ON c.id=m.id_account
 WHERE m.id_transaction=t.id AND c.account_code='1.1.02')
 GROUP BY t.id HAVING bool_and(a.id_tag_type=$2 OR a.id IS NULL)`, description, group)
		if got != want {
			t.Fatalf("%s tags %q, want %q", description, got, want)
		}
	}
	check("Transaksi berlabel", "FIN,MKT")
	check("Transaksi tanpa label", "")
	run("edit")
	check("Transaksi berlabel", "MKT")
}
