package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func seedServiceProjects(t *testing.T, db *pgxpool.Pool) {
	ctx := t.Context()
	// Match the Java service clients.csv and projects.csv. The invoice controller
	// uses PRJ-2024-003 independently, so release these fixtures after this subtest.
	_, err := db.Exec(ctx, `
 INSERT INTO clients(code,name,contact_person,email,phone,address,npwp,active,created_at) VALUES
 ('MANDIRI','PT Bank Mandiri Tbk','Budi Gunawan','info@mandiri.co.id','021-5249797','Jl. Jend. Gatot Subroto Kav. 36-38 Jakarta','01.310.523.4-091.000',true,'2024-01-01 08:00'),
 ('TELKOM','PT Telkom Indonesia Tbk','Ririek Adriansyah','info@telkom.co.id','022-4521234','Jl. Japati No. 1 Bandung','01.000.013.1-093.000',true,'2024-01-01 08:00'),
 ('PERTAMINA','PT Pertamina','Nicke Widyawati','pcc@pertamina.com','021-3815111','Jl. Medan Merdeka Timur No. 1A Jakarta','01.002.028.1-093.000',true,'2024-01-01 08:00');
 INSERT INTO projects(code,name,id_client,status,start_date,end_date,contract_value,description,created_at)
 SELECT p.code,p.name,c.id,p.status,p.start_day::date,p.end_day::date,p.amount,p.description,p.start_day::date
 FROM (VALUES
 ('PRJ-2024-001','Core Banking System Consultation','MANDIRI','ACTIVE','2024-01-01','2024-06-30',600000000,'Konsultasi arsitektur sistem core banking'),
 ('PRJ-2024-002','IT Security Training','MANDIRI','COMPLETED','2024-02-01','2024-02-28',150000000,'Pelatihan keamanan IT untuk tim internal'),
 ('PRJ-2024-003','Digital Transformation Roadmap','TELKOM','ACTIVE','2024-01-15','2024-04-15',450000000,'Penyusunan roadmap transformasi digital'),
 ('PRJ-2024-004','ERP Implementation Support','PERTAMINA','ACTIVE','2024-03-01','2024-12-31',1200000000,'Pendampingan implementasi SAP S/4HANA')
 ) p(code,name,client,status,start_day,end_day,amount,description) JOIN clients c ON c.code=p.client`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := db.Exec(context.Background(), `DELETE FROM projects WHERE code IN ('PRJ-2024-001','PRJ-2024-002','PRJ-2024-003','PRJ-2024-004');
 DELETE FROM clients WHERE code IN ('MANDIRI','TELKOM','PERTAMINA')`)
		if err != nil {
			t.Error(err)
		}
	})
}

func checkServiceClientProjects(t *testing.T, db *pgxpool.Pool, cfg Config) {
	seedServiceProjects(t, db)
	ctx := t.Context()
	var projects json.RawMessage
	err := db.QueryRow(ctx, `SELECT json_object_agg(code,codes) FROM (
 SELECT c.code,array_agg(p.code ORDER BY p.code) codes FROM clients c JOIN projects p ON p.id_client=c.id
 WHERE c.code IN ('MANDIRI','TELKOM','PERTAMINA') GROUP BY c.code) grouped`).Scan(&projects)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/service_client_projects.mjs", srv.URL, string(projects)).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
