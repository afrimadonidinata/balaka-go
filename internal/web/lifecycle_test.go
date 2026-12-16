package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkLifecycle(t *testing.T, db *pgxpool.Pool, cfg Config) {
	t.Helper()
	ctx := t.Context()
	_, err := db.Exec(ctx, `INSERT INTO clients(code,name) VALUES('LC','PT Klien Siklus');
 INSERT INTO vendors(code,name) VALUES('LV','PT Cloud Hosting Indonesia')`)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/lifecycle.mjs", srv.URL).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	var ok bool
	err = db.QueryRow(ctx, `WITH docs AS (
 SELECT id,status,'INVOICE' kind,date '2091-02-01' AS doc_date,15000000 total FROM invoices WHERE invoice_number='INV-LC'
 UNION ALL SELECT id,status,'BILL',date '2091-02-05',6000000 FROM bills WHERE bill_number='BILL-LC'
 ), checks AS (
 SELECT d.id,count(t.id)=1 AND bool_and(t.status='DRAFT' AND t.transaction_date=d.doc_date AND t.amount=d.total AND d.status='PAID'
 AND (SELECT sum(debit_amount)=d.total AND sum(credit_amount)=d.total FROM journal_entries WHERE id_transaction=t.id)) AS is_valid
 FROM docs d LEFT JOIN transactions t ON t.source_document_type=d.kind AND t.source_document_id=d.id GROUP BY d.id
 ) SELECT count(*)=2 AND bool_and(coalesce(is_valid,false)) FROM checks`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("expected paid documents and one balanced linked draft each", err)
	}
}
