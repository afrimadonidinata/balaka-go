package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTemplateController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	_, err := db.Exec(ctx, `
 WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'audit-jt',password,'Audit Template',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'AUDITOR' FROM u;
 INSERT INTO journal_templates(id,template_name,category,cash_flow_category,template_type,description,is_system,active,semantic_description)
 SELECT gen_random_uuid(),'JT '||k,'EXPENSE','OPERATING','SIMPLE','uraian-unik-'||k,k='System',k<>'Inactive','AI '||k
 FROM unnest(ARRAY['System','Inactive','Search','Source','Edit','Version','Execute','Used','Delete','Tag','Audit']) k;
 INSERT INTO journal_template_lines(id,id_journal_template,id_account,position,formula,line_order)
 SELECT gen_random_uuid(),t.id,a.id,l.side,l.expr,l.n FROM journal_templates t CROSS JOIN
 (VALUES('5.1.05','DEBIT','amount',1),('1.1.02','CREDIT','amount * 0.98',2),('2.1.21','CREDIT','amount * 0.02',3)) l(code,side,expr,n)
 JOIN chart_of_accounts a ON a.account_code=l.code WHERE t.template_name LIKE 'JT %';
 INSERT INTO journal_template_tags(id,id_journal_template,tag)
 SELECT gen_random_uuid(),id,CASE WHEN template_name='JT Version' THEN 'versi' ELSE 'audit' END FROM journal_templates WHERE template_name IN ('JT Version','JT Audit')`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, e := db.Exec(context.Background(), `
 DELETE FROM journal_entries WHERE id_transaction IN (SELECT id FROM transactions WHERE description='JT execution');
 DELETE FROM transactions WHERE description='JT execution';
 DELETE FROM journal_templates WHERE template_name LIKE 'JT %' AND id_original_template IS NOT NULL;
 DELETE FROM journal_templates WHERE template_name LIKE 'JT %';
 DELETE FROM users WHERE username='audit-jt'`)
		if e != nil {
			t.Error(e)
		}
	})
	var raw json.RawMessage
	if err = db.QueryRow(ctx, `SELECT json_object_agg(replace(template_name,'JT ',''),id) FROM journal_templates WHERE template_name LIKE 'JT %' OR template_name='Pendapatan Jasa Konsultasi'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, e := exec.CommandContext(ctx, "node", "../../browser/journal_templates.mjs", srv.URL, string(raw)).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	for name, condition := range map[string]string{
		"draft": `EXISTS(SELECT FROM transactions x JOIN journal_templates t ON t.id=x.id_journal_template WHERE t.template_name='JT Execute' AND t.usage_count=1 AND t.last_used_at IS NOT NULL AND x.status='DRAFT' AND x.amount=1234567 AND
 (SELECT array_agg(a.account_code||'|'||trim_scale(j.debit_amount)||'|'||trim_scale(j.credit_amount) ORDER BY a.account_code) FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE j.id_transaction=x.id)=ARRAY['1.1.02|0|1209876','2.1.21|0|24691','5.1.05|1234567|0'])`,
		"history":      `EXISTS(SELECT FROM journal_templates old JOIN journal_templates v ON v.id_original_template=old.id JOIN transactions x ON x.id_journal_template=old.id WHERE old.template_name='JT Version' AND NOT old.is_current_version AND old.version=1 AND v.version=2 AND v.is_current_version AND v.usage_count=1 AND (SELECT formula FROM journal_template_lines WHERE id_journal_template=old.id AND line_order=2)='amount * 0.98' AND EXISTS(SELECT FROM journal_template_tags WHERE id_journal_template=v.id AND tag='versi'))`,
		"metadata":     `EXISTS(SELECT FROM journal_templates WHERE template_name='JT Created' AND keywords=ARRAY['new','test','create'] AND typical_amount_min=50000 AND typical_amount_max=1000000 AND example_merchants IS NULL AND merchant_patterns IS NULL AND active AND NOT is_system AND version=1 AND template_type='SIMPLE')`,
		"unchanged":    `(SELECT count(*) FROM journal_templates WHERE template_name IN ('JT System','JT Audit','JT Source') AND active AND is_current_version AND version=1 AND usage_count=0)=3`,
		"not saved":    `NOT EXISTS(SELECT FROM journal_templates WHERE template_name IN ('JT Preview','JT Illegal','JT Delete'))`,
		"no favorites": `NOT EXISTS(SELECT FROM user_template_preferences p JOIN journal_templates t ON t.id=p.id_journal_template WHERE t.template_name='JT Tag' AND p.is_favorite)`,
	} {
		var ok bool
		if e := db.QueryRow(ctx, "SELECT "+condition).Scan(&ok); e != nil || !ok {
			t.Errorf("%s: %v %v", name, ok, e)
		}
	}
}
