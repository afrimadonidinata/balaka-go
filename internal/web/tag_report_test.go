package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTagReport(t *testing.T, db *pgxpool.Pool, cfg Config) {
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
	raw := f.scalar(`WITH g AS (INSERT INTO tag_types(id,code,name) VALUES(gen_random_uuid(),'RP47','Proyek 47') RETURNING id),
 labels AS (INSERT INTO tags(id,id_tag_type,code,name) SELECT gen_random_uuid(),g.id,n,n||' 47' FROM g CROSS JOIN unnest(ARRAY['Alpha','Beta']) n RETURNING code,id)
 SELECT json_build_object('tags',(SELECT json_object_agg(code,id) FROM labels),
 'bank',(SELECT id FROM chart_of_accounts WHERE account_code='1.1.02'),
 'templates',json_object_agg(j.template_name,json_build_object('id',j.id,'line',l.id)))
 ::text FROM journal_templates j JOIN journal_template_lines l ON l.id_journal_template=j.id
 WHERE j.is_current_version AND l.account_hint='BANK' AND j.template_name IN ('Pendapatan Jasa Training','Bayar Beban Listrik')`)
	if out, err := exec.CommandContext(ctx, "node", "../../browser/tag_report.mjs", srv.URL, raw).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
