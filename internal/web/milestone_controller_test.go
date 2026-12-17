package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkMilestoneController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	seedServiceProjects(t, db)
	var projects []string
	err := db.QueryRow(ctx, `WITH added AS (
 INSERT INTO projects(code,name,contract_value,id_client)
 SELECT 'MS-'||k,'Proyek Milestone '||k,100000000,c.id FROM clients c
 CROSS JOIN unnest(ARRAY['New','Invalid','Auto','Edit','Update','Start','Complete','Reset','Keep','Delete']) k
 WHERE c.code='MANDIRI' RETURNING id)
 SELECT array_agg(id::text) FROM added`).Scan(&projects)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM projects WHERE id::text=ANY($1)", projects); err != nil {
			t.Error(err)
		}
	})
	var raw json.RawMessage
	err = db.QueryRow(ctx, `WITH added AS (
 INSERT INTO project_milestones(id_project,name,sequence,weight_percent,status,actual_date,target_date,description)
 SELECT p.id,v.name,v.seq,v.weight,v.status,CASE WHEN v.status='COMPLETED' THEN current_date END,
 CASE WHEN v.name='Desain' THEN date '2027-06-30' END,CASE WHEN v.name='Desain' THEN 'Desain arsitektur' END
 FROM (VALUES ('Auto','Existing',5,20,'PENDING'),('Edit','First',1,10,'PENDING'),
 ('Edit','Desain',2,35,'PENDING'),('Edit','Third',3,10,'PENDING'),('Update','Draft',1,10,'PENDING'),
 ('Start','Start',1,10,'PENDING'),('Complete','Complete',1,10,'IN_PROGRESS'),('Reset','Reset',1,10,'COMPLETED'),
 ('Keep','Keep',1,10,'PENDING'),('Delete','Delete',1,10,'PENDING')) v(k,name,seq,weight,status)
 JOIN projects p ON p.code='MS-'||v.k RETURNING id,name)
 SELECT json_object_agg(name,id) FROM added`).Scan(&raw)
	if err != nil {
		t.Fatal(err)
	}
	var ids map[string]string
	if err = json.Unmarshal(raw, &ids); err != nil {
		t.Fatal(err)
	}
	var today, target string
	if err = db.QueryRow(ctx, "SELECT current_date::text,make_date(extract(year from current_date)::int+1,3,15)::text").Scan(&today, &target); err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/milestones.mjs", srv.URL, string(raw), today, target).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	rows, err := list(ctx, db, `SELECT p.code,m.id,m.name,m.sequence,m.weight_percent,m.status,m.target_date,m.actual_date,m.description
 FROM project_milestones m JOIN projects p ON p.id=m.id_project WHERE p.id::text=ANY($1)`, projects)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]obj{
		"Analisis":     {"code": "MS-New", "sequence": 3.0, "weight_percent": 40.0, "target_date": target, "description": "Workshop dan dokumen kebutuhan"},
		"Auto":         {"code": "MS-Auto", "sequence": 6.0, "weight_percent": 10.0},
		"Existing":     {"id": ids["Existing"], "sequence": 5.0},
		"First":        {"id": ids["First"], "sequence": 1.0},
		"Desain":       {"id": ids["Desain"], "sequence": 2.0},
		"Third":        {"id": ids["Third"], "sequence": 3.0},
		"Implementasi": {"id": ids["Draft"], "sequence": 4.0, "weight_percent": 50.0, "target_date": "2027-09-01", "description": "Deskripsi baru"},
		"Start":        {"id": ids["Start"], "status": "IN_PROGRESS"},
		"Complete":     {"id": ids["Complete"], "status": "COMPLETED", "actual_date": today},
		"Reset":        {"id": ids["Reset"]},
		"Keep":         {"id": ids["Keep"]},
	}
	for _, row := range rows {
		name := row["name"].(string)
		want, ok := expected[name]
		if !ok {
			t.Errorf("unexpected milestone %v", row)
			continue
		}
		delete(expected, name)
		if want["status"] == nil {
			want["status"] = "PENDING"
		}
		if row["actual_date"] != want["actual_date"] {
			t.Error("actual date", row)
		}
		for k, v := range want {
			if row[k] != v {
				t.Errorf("%s %s = %v, want %v", name, k, row[k], v)
			}
		}
	}
	if len(expected) > 0 {
		t.Fatal("missing milestones", expected)
	}
}
