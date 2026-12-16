package web

import (
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkPaymentTracking(t *testing.T, db *pgxpool.Pool, base string) {
	t.Helper()
	ctx := t.Context()
	_, err := db.Exec(ctx, `
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,tax_amount,status)
 SELECT n,id,CASE WHEN n='PT-D' THEN DATE '2087-03-01' ELSE DATE '2087-02-01' END,
 CASE WHEN n='PT-D' THEN DATE '2087-03-31' ELSE DATE '2087-03-01' END,CASE WHEN n='PT-D' THEN 500000 ELSE 10000000 END,
 CASE WHEN n='PT-D' THEN 0 ELSE 1100000 END,CASE WHEN n='PT-D' THEN 'DRAFT' ELSE 'SENT' END
 FROM clients CROSS JOIN (VALUES ('PT-D'),('PT-P'),('PT-S'),('PT-X')) v(n) WHERE code='C01';
 INSERT INTO bills(bill_number,id_vendor,bill_date,due_date,amount,tax_amount,status)
 SELECT n,id,d,d+interval '1 month',a,t,s FROM vendors CROSS JOIN
 (VALUES ('PT-B',DATE '2087-02-05',5000000,550000,'APPROVED'),('PT-X',DATE '2087-04-01',1000000,0,'APPROVED'),('PT-D',DATE '2087-04-02',200000,0,'DRAFT')) v(n,d,a,t,s) WHERE code='V01';`)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "node", "../../browser/payments.mjs", base).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	rows, err := list(ctx, db, `WITH docs AS (
 SELECT invoice_number num,status,paid_at,p.payment_date,p.amount,p.payment_method,p.reference_number,p.notes
 FROM invoices LEFT JOIN invoice_payments p ON id_invoice=invoices.id WHERE invoice_number LIKE 'PT-%'
 UNION ALL
 SELECT 'B-'||bill_number,status,paid_at,p.payment_date,p.amount,p.payment_method,p.reference_number,p.notes
 FROM bills LEFT JOIN bill_payments p ON id_bill=bills.id WHERE bill_number LIKE 'PT-%')
 SELECT num,status,paid_at IS NOT NULL paid,coalesce(string_agg(concat_ws('|',payment_date,amount,payment_method,reference_number,notes),',' ORDER BY payment_date) FILTER(WHERE amount IS NOT NULL),'') history FROM docs GROUP BY num,status,paid_at`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"PT-D": {"DRAFT", ""}, "B-PT-D": {"DRAFT", ""}, "B-PT-X": {"APPROVED", ""},
		"PT-P":   {"PARTIAL", "2087-02-15|3000000.00|CASH|KW-001|Termin pertama"},
		"PT-X":   {"PARTIAL", "2087-02-10|10000000.00|TRANSFER|TRF-1|"},
		"PT-S":   {"PAID", "2087-02-10|4000000.00|TRANSFER|TRF-1|,2087-02-20|7100000.00|TRANSFER|TRF-2|"},
		"B-PT-B": {"PAID", "2087-02-25|2000000.00|TRANSFER|TRF-BILL-1|DP,2087-03-05|3550000.00|CHECK|GIRO-7|"},
	}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for _, r := range rows {
		v := want[r["num"].(string)]
		if r["status"] != v[0] || r["paid"] != (v[0] == "PAID") || r["history"] != v[1] {
			t.Error(r, v)
		}
	}
}
