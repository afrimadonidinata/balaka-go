package web

import (
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func checkBillController(t *testing.T, db *pgxpool.Pool, cfg Config) {
	t.Helper()
	ctx := t.Context()
	_, err := db.Exec(ctx, `
 INSERT INTO vendors(code,name) VALUES ('BV','PT Pemasok Tagihan');
 INSERT INTO bills(bill_number,id_vendor,bill_date,due_date,amount,tax_amount,vendor_invoice_number,status)
 SELECT n,id,d,d+30,amount,tax,ref,state FROM vendors CROSS JOIN (VALUES
 ('BC-1',DATE '2085-01-10',1000000,110000,'FV-1','DRAFT'),
 ('BC-2',DATE '2085-01-20',500000,0,NULL,'APPROVED'),
 ('BC-5',DATE '2085-05-01',100000,0,NULL,'DRAFT'),
 ('BC-6',DATE '2085-06-01',400000,0,'FV-6','DRAFT'),
 ('BC-7',DATE '2085-07-01',100000,0,NULL,'DRAFT'),
 ('BC-OTHER',DATE '2085-07-02',200000,0,NULL,'DRAFT'),
 ('BC-8',DATE '2085-08-05',2800000,253000,NULL,'DRAFT'),
 ('BC-9',DATE '2085-09-01',150000,0,NULL,'DRAFT'),
 ('BC-10',DATE '2085-10-01',800000,0,NULL,'DRAFT'),
 ('BC-11',DATE '2085-11-01',300000,0,NULL,'DRAFT')) v(n,d,amount,tax,ref,state)
 WHERE code=CASE WHEN n IN ('BC-1','BC-2') THEN 'BV' ELSE 'LV' END;
 INSERT INTO bill_lines(id_bill,description,id_expense_account,quantity,unit_price,tax_rate,amount,tax_amount,line_order)
 SELECT b.id,descr,a.id,q,price,rate,q*price,coalesce(q*price*rate/100,0),ord FROM (VALUES
 ('BC-1','Sewa server','5.1.20',1,1000000,11,0),
 ('BC-2','Lisensi','5.1.21',2,250000,NULL,0),
 ('BC-5','Asli','5.1.20',1,100000,NULL,0),
 ('BC-6','Hosting','5.1.20',1,400000,NULL,0),
 ('BC-7','Edit','5.1.20',1,100000,NULL,0),
 ('BC-OTHER','Lain','5.1.20',1,200000,NULL,0),
 ('BC-8','Server A','5.1.20',2,1000000,11,0),
 ('BC-8','Lisensi','5.1.21',1,500000,NULL,1),
 ('BC-8','Server B','5.1.20',1,300000,11,2),
 ('BC-9','Ada akun','5.1.20',1,100000,NULL,0),
 ('BC-9','Tanpa akun',NULL,1,50000,NULL,1),
 ('BC-10','Hosting','5.1.20',1,800000,NULL,0),
 ('BC-11','Batal','5.1.20',1,300000,NULL,0)) v(n,descr,code,q,price,rate,ord)
 JOIN bills b ON b.bill_number=n LEFT JOIN chart_of_accounts a ON a.account_code=v.code;`)
	if err != nil {
		t.Fatal(err)
	}
	var vendor string
	if err = db.QueryRow(ctx, "SELECT id::text FROM vendors WHERE code='BV'").Scan(&vendor); err != nil {
		t.Fatal(err)
	}
	before, err := list(ctx, db, "SELECT bill_number n,id FROM bills ORDER BY bill_number")
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/bills.mjs", srv.URL, vendor).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatal(sql, err)
		}
	}
	check("SELECT count(*)=$1 FROM bills", len(before))
	for _, b := range before {
		n := b["n"].(string)
		switch n {
		case "BC-6":
			n = "BILL-UPD-6"
		case "BC-7":
			n = "BILL-FIX-7"
		case "BC-11":
			check("SELECT NOT EXISTS(SELECT FROM bills WHERE id=$1)", b["id"])
			continue
		}
		check("SELECT bill_number=$2 FROM bills WHERE id=$1", b["id"], n)
	}
	check(`SELECT id_vendor=$1 AND notes='Tagihan bulanan' AND bill_date='2085-03-01' AND due_date='2085-03-31' AND status='DRAFT' AND amount=5000000 AND tax_amount=330000 FROM bills WHERE vendor_invoice_number='FV-3'`, vendor)
	check(`SELECT due_date='2085-06-15' AND amount=1200000 AND tax_amount=132000 FROM bills WHERE bill_number='BILL-UPD-6'`)
	check("SELECT amount=100000 FROM bills WHERE bill_number='BC-5'")
	check("SELECT amount=150000 FROM bills WHERE bill_number='BILL-FIX-7'")
	check("SELECT amount=200000 FROM bills WHERE bill_number='BC-OTHER'")
	check(`SELECT string_agg(concat_ws('|',line_order,l.description,account_code,quantity,unit_price,coalesce(tax_rate::text,'null'),l.amount,l.tax_amount),',' ORDER BY bill_number,line_order)=$1
 FROM bill_lines l JOIN bills b ON b.id=id_bill JOIN chart_of_accounts a ON a.id=id_expense_account WHERE bill_number IN ('BC-OTHER','BILL-UPD-6') OR vendor_invoice_number='FV-3'`,
		"0|Lain|5.1.20|1.00|200000.00|null|200000.00|0.00,0|Sewa server, Maret|5.1.20|2.00|1500000.00|11.00|3000000.00|330000.00,1|Lisensi IDE|5.1.21|1.00|2000000.00|null|2000000.00|0.00,0|Hosting Juni|5.1.21|3.00|400000.00|11.00|1200000.00|132000.00")
	check("SELECT status='PAID' AND paid_at IS NOT NULL FROM bills WHERE bill_number='BC-10'")
	check("SELECT status='DRAFT' AND approved_at IS NULL AND NOT EXISTS(SELECT FROM transactions WHERE source_document_id=b.id) FROM bills b WHERE bill_number='BC-9'")
	check("SELECT status='APPROVED' AND approved_by='wizard' AND approved_at IS NOT NULL FROM bills WHERE bill_number='BC-8'")
	drafts, err := list(ctx, db, `SELECT t.id,t.amount::text amount,t.description FROM transactions t JOIN journal_templates j ON j.id=t.id_journal_template JOIN bills b ON b.id=t.source_document_id
 WHERE b.bill_number='BC-8' AND t.source_document_type='BILL' AND t.status='DRAFT' AND t.transaction_date='2085-08-05' AND j.template_name='Tagihan Vendor' ORDER BY t.amount DESC`)
	if err != nil || len(drafts) != 2 {
		t.Fatal(drafts, err)
	}
	for i, d := range drafts {
		if d["amount"] != []string{"2553000.00", "500000.00"}[i] || d["description"] != []string{"Tagihan BC-8 - Beban Cloud & Server", "Tagihan BC-8 - Beban Software & Lisensi"}[i] {
			t.Fatal(d)
		}
		id := d["id"].(string)
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return postJournal(ctx, tx, id, "wizard") }); err != nil {
			t.Fatal(err)
		}
		check(`SELECT string_agg(account_code||':'||(debit_amount-credit_amount)::text,',' ORDER BY account_code)=$2 FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE id_transaction=$1 AND posted_at IS NOT NULL`, id, []string{"1.1.25:253000.00,2.1.01:-2553000.00,5.1.20:2300000.00", "2.1.01:-500000.00,5.1.21:500000.00"}[i])
	}
}
