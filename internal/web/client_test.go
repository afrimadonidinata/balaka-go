package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkClients(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO clients(code,name,contact_person,email,phone,address,npwp,active)
 SELECT 'CC-'||suffix,label,'Kontak '||suffix,'kontak-'||lower(suffix)||'@example.com','021-5550123','Jl. Uji '||suffix,
 '02.345.678.9-012.'||lpad(row_number() OVER(ORDER BY suffix)::text,3,'0'),enabled
 FROM (VALUES ('LIST','Daftar 47',true),('ON','Aktif Status47',true),('OFF','Nonaktif Status47',false),
 ('ALPHA','Alpha Cari47',true),('BETA','Beta Cari47',true),('ORIG','Asli 47',true),
 ('DETAIL','Detail 47',true),('INV','Invoice 47',true),('EDIT','Edit 47',true),
 ('RENAME','Ubah 47',true),('DUP','Ubah Duplikat 47',true),('KEEP','Batal 47',true),
 ('STOP','Nonaktifkan 47',true),('START','Aktifkan 47',false)) v(suffix,label,enabled);
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,tax_amount,status)
 SELECT 'INV-'||code,id,current_date,current_date+30,10000000,1100000,'DRAFT' FROM clients WHERE code IN ('CC-INV','CC-RENAME');`)
	if err != nil {
		t.Fatal(err)
	}
	before, err := list(ctx, db, "SELECT id,code,name,active,npwp FROM clients WHERE code LIKE 'CC-%' ORDER BY code")
	if err != nil || len(before) != 14 {
		t.Fatal("client fixtures", err)
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM clients").Scan(&count); err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/clients.mjs", srv.URL).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	check := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
			t.Fatal(query, err)
		}
	}
	check(`SELECT count(*)=$1 AND bool_and(code NOT IN ('CC-EMPTY','CC-BAD','CC-RENAME','CC-DUP') AND name<>'Duplikat 47') FROM clients`, count+1)
	check(`SELECT name='PT Klien Baru CC-NEW' AND contact_person='Siti Rahma' AND email='siti@cc-new.example.com' AND phone='021-5550123'
 AND address='Jl. Sudirman No. 1 Jakarta' AND notes='Catatan CC-NEW' AND id_type='TIN' AND npwp='01.234.567.8-901.000'
 AND nitku='0123456789010000000000' AND active FROM clients WHERE code='CC-NEW'`)
	for _, row := range before {
		code, name, active, npwp := row["code"], row["name"], row["active"], row["npwp"]
		switch code {
		case "CC-RENAME":
			code, name, npwp = "CC-UPDATED", "PT Diperbarui CC-UPDATED", "1234567890123456"
		case "CC-DUP":
			code = "CC-FIXED"
		case "CC-STOP":
			active = false
		case "CC-START":
			active = true
		}
		check("SELECT code=$2 AND name=$3 AND active=$4 AND npwp=$5 FROM clients WHERE id=$1", row["id"], code, name, active, npwp)
	}
	check("SELECT c.code='CC-UPDATED' FROM invoices i JOIN clients c ON c.id=i.id_client WHERE invoice_number='INV-CC-RENAME'")
	check("SELECT email='baru@cc-updated.example.com' AND contact_person='Kontak RENAME' FROM clients WHERE code='CC-UPDATED'")
}
