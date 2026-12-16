package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkVendors(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO vendors(code,name,contact_person,phone,payment_term_days,id_default_expense_account,active)
 SELECT 'VND-'||suffix,label,'Kontak '||suffix,'081234567890',30,a.id,enabled FROM chart_of_accounts a CROSS JOIN (VALUES
 ('LIST','Daftar Vendor 47',true),('FIND','Cari Vendor 47',true),('OTHER','Lain Vendor 47',true),
 ('ON','Status 47 A',true),('OFF','Status 47 B',false),('ORIG','Asli 47',true),
 ('EDIT','Edit 47',true),('RENAME','Ubah 47',true),('DUP','Ubah Duplikat 47',true),
 ('KEEP','Batal 47',true),('TOGGLE','Status Ubah 47',true),('PICK','Picker 47 A',true),('HIDE','Picker 47 B',false)
 ) v(suffix,label,enabled) WHERE account_code='5.1.20'`)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	var account, pick string
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM vendors),id_default_expense_account::text,id::text FROM vendors WHERE code='VND-PICK'`).Scan(&count, &account, &pick); err != nil {
		t.Fatal(err)
	}
	before, err := list(ctx, db, "SELECT id,code,name,active FROM vendors WHERE code LIKE 'VND-%'")
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/vendors.mjs", srv.URL, account, pick).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	var encrypted string
	var ok bool
	err = db.QueryRow(ctx, `SELECT npwp, name='PT Pemasok VND-ALL' AND active AND contact_person='Andi Wijaya' AND email='andi@pemasok.example.com' AND phone='021-5550123'
 AND payment_term_days=45 AND id_default_expense_account=$1 AND address='Jl. Sudirman No. 1 Jakarta' AND nitku='0123456789012345000000'
 AND bank_name='Bank BCA' AND bank_account_number='1234567890' AND bank_account_name=name AND notes='Pemasok server'
 AND (SELECT count(*) FROM vendors)=$2 FROM vendors WHERE code='VND-ALL'`, account, count+1).Scan(&encrypted, &ok)
	if err != nil || !ok {
		t.Fatal("vendor fields or count", err)
	}
	if plain, err := security.Open(cfg.Key, encrypted); err != nil || plain != "01.234.567.8-901.000" {
		t.Fatal("encrypted vendor NPWP", err)
	}
	for _, row := range before {
		code, name := row["code"], row["name"]
		switch code {
		case "VND-RENAME":
			code, name = "VND-UPDATED", "PT Diperbarui VND-UPDATED"
		case "VND-DUP":
			code, name = "VND-FIXED", "Nama Baru VND-FIXED"
		}
		err = db.QueryRow(ctx, "SELECT code=$2 AND name=$3 AND active=$4 FROM vendors WHERE id=$1", row["id"], code, name, row["active"]).Scan(&ok)
		if err != nil || !ok {
			t.Fatal("unexpected vendor change", code, err)
		}
	}
	err = db.QueryRow(ctx, `SELECT payment_term_days=14 AND bank_name='Bank Mandiri' AND contact_person='Kontak RENAME'
 AND id_default_expense_account IS NULL AND NOT EXISTS(SELECT FROM vendors WHERE code IN ('VND-RENAME','VND-DUP')) FROM vendors WHERE code='VND-UPDATED'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("vendor rename", err)
	}
}
