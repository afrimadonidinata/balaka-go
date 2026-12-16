package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkInvoiceController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	t.Helper()
	ctx := t.Context()
	cfg.UploadDir = t.TempDir()
	_, err := db.Exec(ctx, `
 UPDATE company_config SET company_name='PT Laporan',tax_id='123456789012345',signing_officer_name='Rina';
 WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'audit-inv',password,'Audit Invoice',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'AUDITOR' FROM u;
 INSERT INTO clients(code,name) VALUES ('CT','PT Klien Filter'),('PG','Halaman'),('EMPTY','Kosong'),('PR','Workshop'),('MK','Pelunasan');
 INSERT INTO projects(code,name,id_client) SELECT 'PRJ-2024-003','Transformasi',id FROM clients WHERE code='PR';
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,status)
 SELECT 'CT-'||state,id,current_date,current_date+30,2500000,state FROM clients
 CROSS JOIN (VALUES ('DRAFT'),('SENT'),('PARTIAL'),('PAID'),('CANCELLED')) f(state) WHERE code='CT';
 INSERT INTO invoice_payments(id_invoice,payment_date,amount,payment_method) SELECT id,current_date,1000000,'TRANSFER' FROM invoices WHERE invoice_number='CT-PARTIAL';
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount)
 SELECT 'PG-'||n,id,current_date-n,current_date-n+30,2500000 FROM clients CROSS JOIN generate_series(0,20) n WHERE code='PG';
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,status)
 SELECT 'MK-SENT',id,current_date,current_date+30,2500000,'SENT' FROM clients WHERE code='MK';
 INSERT INTO invoices(invoice_number,id_client,id_project,invoice_date,due_date,amount,tax_amount,notes)
 SELECT 'PR-PRINT',id_client,id,current_date,current_date+30,10000000,1100000,'Transfer ke rekening perusahaan' FROM projects WHERE code='PRJ-2024-003';
 INSERT INTO invoice_lines(id_invoice,description,quantity,unit_price,tax_rate,tax_amount,amount)
 SELECT id,'Workshop transformasi digital',2,5000000,11,1100000,10000000 FROM invoices WHERE invoice_number='PR-PRINT';
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount)
 SELECT 'PR-OTHER',id,current_date,current_date+30,2500000 FROM clients WHERE code='PR';`)
	if err != nil {
		t.Fatal(err)
	}
	var draft, sent, overdue, paid string
	if err = db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE status='DRAFT')::text,count(*) FILTER(WHERE status='SENT')::text,count(*) FILTER(WHERE status='OVERDUE')::text,count(*) FILTER(WHERE status='PAID')::text FROM invoices`).Scan(&draft, &sent, &overdue, &paid); err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, e := exec.CommandContext(ctx, "node", "../../browser/invoices.mjs", srv.URL, draft, sent, overdue, paid).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	var ok bool
	err = db.QueryRow(ctx, `SELECT count(*)=6 AND bool_and(CASE WHEN invoice_number='MK-SENT' THEN status='PAID' AND paid_at IS NOT NULL ELSE invoice_number='CT-'||status END) FROM invoices WHERE invoice_number LIKE 'CT-%' OR invoice_number='MK-SENT'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("unexpected invoice transition", err)
	}
}
