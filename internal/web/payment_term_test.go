package web

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func checkPaymentTerms(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	seedServiceProjects(t, db)
	var projects []string
	err := db.QueryRow(ctx, `WITH added AS (
 INSERT INTO projects(code,name,id_client,contract_value,status)
 SELECT 'PT-'||k,'Proyek '||k,CASE WHEN k<>'None' THEN c.id END,200000000,
 CASE WHEN k='Closed' THEN 'COMPLETED' ELSE 'ACTIVE' END
 FROM clients c CROSS JOIN unnest(ARRAY['New','Invalid','Edit','Delete','Invoice','None','Empty','Progress','Late','Link','UAT','Closed']) k
 WHERE c.code='MANDIRI' RETURNING id)
 SELECT array_agg(id::text) FROM added`).Scan(&projects)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, sql := range []string{"DELETE FROM invoices WHERE id_project::text=ANY($1)", "DELETE FROM projects WHERE id::text=ANY($1)"} {
			if _, err := db.Exec(context.Background(), sql, projects); err != nil {
				t.Error(err)
			}
		}
	})
	_, err = db.Exec(ctx, `INSERT INTO project_milestones(id_project,sequence,name,weight_percent,status,target_date,actual_date)
 SELECT p.id,v.seq,v.name,v.weight,v.status,current_date+days,CASE WHEN v.status='COMPLETED' THEN current_date END
 FROM (VALUES ('New',1,'Go Live',100,'PENDING',NULL),('Edit',1,'Desain',100,'PENDING',NULL),
 ('Progress',2,'Implementasi',70,'PENDING',NULL),('Progress',1,'Plan',30,'PENDING',NULL),
 ('Late',1,'Pending',10,'PENDING',-1),('Late',2,'Started',10,'IN_PROGRESS',-1),
 ('Late',3,'Done',10,'COMPLETED',-1),('Late',4,'Future',10,'PENDING',30),
 ('Link',1,'Pilot',100,'PENDING',NULL),('UAT',1,'UAT',100,'PENDING',NULL),('Closed',1,'Final',100,'PENDING',NULL))
 v(k,seq,name,weight,status,days) JOIN projects p ON p.code='PT-'||v.k;
 INSERT INTO project_payment_terms(id_project,sequence,name,percentage,amount,due_trigger,id_milestone,due_date)
 SELECT p.id,v.seq,v.name,v.pct,v.amount,v.trigger,m.id,
 CASE v.k WHEN 'Edit' THEN date '2027-06-30' WHEN 'Invoice' THEN current_date+45 END
 FROM (VALUES ('Edit',2,'Termin desain',40,NULL,'ON_MILESTONE'),('Delete',1,'Hapus',10,NULL,'ON_SIGNING'),
 ('Invoice',1,'Tetap',NULL,12500000,'FIXED_DATE'),('None',1,'Tanpa Klien',10,NULL,'ON_SIGNING'),
 ('UAT',1,'Termin UAT',25,NULL,'ON_MILESTONE'),('Closed',1,'Pelunasan',100,NULL,'ON_COMPLETION'))
 v(k,seq,name,pct,amount,trigger) JOIN projects p ON p.code='PT-'||v.k
 LEFT JOIN project_milestones m ON m.id_project=p.id AND v.trigger='ON_MILESTONE'`)
	if err != nil {
		t.Fatal(err)
	}
	var raw json.RawMessage
	err = db.QueryRow(ctx, `SELECT json_object_agg(name,id) FROM (
 SELECT name,id FROM project_milestones WHERE id_project::text=ANY($1)
 UNION ALL SELECT name,id FROM project_payment_terms WHERE id_project::text=ANY($1)) x`, projects).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	for _, suite := range []string{"PaymentTermControllerFunctionalTest", "ServiceMilestonePaymentTermTest"} {
		t.Run(suite, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), "node", "../../browser/payment_terms.mjs", srv.URL, string(raw), suite).CombinedOutput()
			if err != nil {
				t.Fatal(err, string(out))
			}
			var invoice string
			if err = json.Unmarshal(out, &invoice); err != nil {
				t.Fatal(err, string(out))
			}
			code, amount, days, term := "PT-Invoice", 12500000, 45, "Tetap"
			if suite == "ServiceMilestonePaymentTermTest" {
				code, amount, days, term = "PT-UAT", 50000000, 14, "Termin UAT"
			}
			var valid bool
			err = db.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(i.invoice_number=$1 AND i.amount=$2::int AND i.due_date=current_date+$3::int
 AND i.invoice_date=current_date AND i.status='DRAFT' AND i.id_client=p.id_client AND t.id_project=p.id
 AND i.notes='Generated from payment term: '||t.name AND t.name=$4)
 FROM invoices i JOIN projects p ON p.id=i.id_project LEFT JOIN project_payment_terms t ON t.id=i.id_payment_term WHERE p.code=$5`, invoice, amount, days, term, code).Scan(&valid)
			if err != nil || !valid {
				t.Fatal("invoice mismatch", invoice, err)
			}
			checkSavedTerms(t, db, raw, suite == "ServiceMilestonePaymentTermTest")
		})
	}
}

func checkSavedTerms(t *testing.T, db *pgxpool.Pool, raw json.RawMessage, service bool) {
	ctx := t.Context()
	var ids map[string]string
	if err := json.Unmarshal(raw, &ids); err != nil {
		t.Fatal(err)
	}
	codes := []string{"PT-New", "PT-Edit", "PT-Invalid", "PT-Delete", "PT-Invoice", "PT-None"}
	if service {
		codes = []string{"PT-Link", "PT-UAT", "PT-Closed", "PT-Empty", "PT-Progress", "PT-Late"}
	}
	rows, err := list(ctx, db, `SELECT p.code,t.id,t.sequence,t.name,t.due_trigger,t.amount,t.percentage,t.due_date,t.id_milestone
 FROM project_payment_terms t JOIN projects p ON p.id=t.id_project WHERE p.code=ANY($1)`, codes)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]obj{
		"DP":          {"code": "PT-New", "sequence": 1.0, "due_trigger": "FIXED_DATE", "amount": 150000000.0, "percentage": nil, "due_date": "2027-03-15"},
		"Sisa":        {"code": "PT-New", "sequence": 2.0, "percentage": 70.0, "amount": nil, "due_trigger": "ON_COMPLETION"},
		"Revisi":      {"id": ids["Termin desain"], "sequence": 5.0, "due_trigger": "FIXED_DATE", "amount": 25000000.0, "percentage": nil, "due_date": "2027-06-30", "id_milestone": nil},
		"Tetap":       {"id": ids["Tetap"]},
		"Tanpa Klien": {"id": ids["Tanpa Klien"]},
	}
	if service {
		want = map[string]obj{
			"Termin pilot": {"code": "PT-Link", "id_milestone": ids["Pilot"], "due_trigger": "ON_MILESTONE", "percentage": 25.0},
			"Termin UAT":   {"id": ids["Termin UAT"]},
			"Pelunasan":    {"id": ids["Pelunasan"]},
		}
	}
	for _, row := range rows {
		key := row["name"].(string)
		values, ok := want[key]
		if !ok {
			t.Errorf("unexpected term %v", row)
		}
		for k, v := range values {
			if row[k] != v {
				t.Errorf("%s %s = %v, want %v", key, k, row[k], v)
			}
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Error("missing terms", want)
	}
	var n int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM invoices WHERE id_project IN (SELECT id FROM projects WHERE code=ANY($1)) OR id_payment_term=$2", codes, ids["Tanpa Klien"]).Scan(&n); err != nil || n != 1 {
		t.Fatal("unexpected invoices", n, err)
	}
}
