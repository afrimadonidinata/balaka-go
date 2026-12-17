package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkProjectController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	seedServiceProjects(t, db)
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO projects(code,name,id_client,description,contract_value,budget_amount,start_date,end_date,status)
 SELECT 'PC-'||k, k||' '||suffix,c.id,'Deskripsi PC-'||k,100000000,80000000,'2027-01-15','2027-12-31',state
 FROM (VALUES ('Alpha','pairtest','MANDIRI','ACTIVE'),('Beta','pairtest','TELKOM','COMPLETED'),
 ('Edit','test','MANDIRI','ACTIVE'),('Rename','test','MANDIRI','ACTIVE'),('Dismiss','test','MANDIRI','ACTIVE'),
 ('Complete','test','MANDIRI','ACTIVE'),('Archive','test','MANDIRI','ACTIVE'),('Reactivate','test','MANDIRI','COMPLETED'))
 v(k,suffix,client,state) JOIN clients c ON c.code=v.client`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := db.Exec(context.Background(), `DELETE FROM projects WHERE code IN ('PC-Alpha','PC-Beta','PC-Edit','PC-Rename','PC-Fixed','PC-Dismiss','PC-Complete','PC-Archive','PC-Reactivate','PC-New','PC-Blank')`)
		if err != nil {
			t.Error(err)
		}
	})
	var ids json.RawMessage
	err = db.QueryRow(ctx, `SELECT json_object_agg(code,id) FROM (
 SELECT code,id FROM projects WHERE code LIKE 'PC-%' UNION ALL SELECT code,id FROM clients WHERE code IN ('MANDIRI','TELKOM')) v`).Scan(&ids)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/projects.mjs", srv.URL, string(ids)).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	var original map[string]string
	if err := json.Unmarshal(ids, &original); err != nil {
		t.Fatal(err)
	}
	for code, status := range map[string]string{"PC-New": "ACTIVE", "PC-Edit": "ACTIVE", "PC-Fixed": "ACTIVE", "PC-Beta": "COMPLETED", "PC-Dismiss": "ACTIVE", "PC-Complete": "COMPLETED", "PC-Archive": "ARCHIVED", "PC-Reactivate": "ACTIVE"} {
		p, err := findProject(ctx, db, projectKey{code: code})
		if err != nil || p["status"] != status {
			t.Fatalf("%s: %v %v", code, p, err)
		}
		want := obj{}
		switch code {
		case "PC-New":
			want = obj{"name": "Proyek Baru PC-New", "id_client": original["MANDIRI"], "contract_value": "250000000.00", "budget_amount": "180000000.00", "start_date": "2027-01-10", "end_date": "2027-06-30", "description": "Deskripsi PC-New"}
		case "PC-Edit":
			want = obj{"id": original[code], "name": "Updated", "id_client": original["TELKOM"], "contract_value": "100000000.00", "budget_amount": "80000000.00", "start_date": "2027-01-15", "end_date": "2028-03-31"}
		case "PC-Fixed":
			want = obj{"id": original["PC-Rename"], "name": "Diperbaiki"}
		case "PC-Beta":
			want = obj{"id": original[code], "name": "Beta pairtest", "id_client": original["TELKOM"]}
		}
		for k, v := range want {
			if p[k] != v {
				t.Errorf("%s %s = %v, want %v", code, k, p[k], v)
			}
		}
	}
	var invalid bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM projects WHERE code IN ('PC-Blank','PC-Rename') OR name='Duplicate PC-Beta')").Scan(&invalid); err != nil || invalid {
		t.Fatal("invalid write", invalid, err)
	}
}
