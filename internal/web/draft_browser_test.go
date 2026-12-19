package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkDraftBrowser(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	var template string
	if e = db.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name='Bayar Beban Telekomunikasi' AND is_current_version").Scan(&template); e != nil {
		t.Fatal(e)
	}
	var ids string
	e = db.QueryRow(ctx, `WITH saved AS (
 INSERT INTO draft_transactions(source,merchant_name,status,source_reference,amount,transaction_date,created_at,processed_by,rejection_reason)
 SELECT 'MANUAL',name,state,'REF-'||n,75250,'2060-02-03',now()+n*interval '1 second',CASE WHEN state<>'PENDING' THEN 'reviewer' END,CASE WHEN state='REJECTED' THEN 'Duplikat' END
 FROM (VALUES (1,'Hapus','PENDING'),(2,'Toko','APPROVED'),(3,'Duplikat','REJECTED'),(4,'Indomaret','PENDING'),(5,'Api','PENDING'),(6,'Telkomsel','PENDING')) v(n,name,state)
 RETURNING id,merchant_name) SELECT json_object_agg(merchant_name,id)::text FROM saved`).Scan(&ids)
	if e != nil {
		t.Fatal(e)
	}
	if out, e := exec.CommandContext(ctx, "node", "../../browser/drafts.mjs", srv.URL, ids, template).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	var ok bool
	e = db.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(d.status='APPROVED' AND d.processed_by='wizard' AND t.status='DRAFT' AND t.id_journal_template=$1 AND t.transaction_date=d.transaction_date AND t.reference_number=d.source_reference AND
 ((d.merchant_name='Telkomsel' AND t.amount=88500 AND t.description='Pulsa kantor') OR (d.merchant_name='Api' AND t.amount=d.amount AND t.description=d.merchant_name)))
 AND (SELECT count(*) FROM transactions)=2
 AND NOT EXISTS(SELECT FROM draft_transactions WHERE merchant_name='Hapus')
 AND EXISTS(SELECT FROM draft_transactions WHERE merchant_name='Indomaret' AND status='REJECTED' AND processed_by='wizard' AND id_transaction IS NULL AND rejection_reason='Bukan pengeluaran kantor')
 AND EXISTS(SELECT FROM draft_transactions WHERE merchant_name='Duplikat' AND status='REJECTED')
 FROM draft_transactions d JOIN transactions t ON t.id=d.id_transaction`, template).Scan(&ok)
	if e != nil || !ok {
		t.Fatal("draft review persistence", e)
	}
}
