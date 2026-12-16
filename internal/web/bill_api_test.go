package web

import (
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkBillAPI(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	server, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server)
	defer srv.Close()
	var vendors, bills int
	if err := db.QueryRow(ctx, "SELECT (SELECT count(*) FROM vendors),count(*) FROM bills").Scan(&vendors, &bills); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, "node", "../../browser/bill_api.mjs", srv.URL).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var ids struct{ ID, VendorID, VendorCode, BillNumber, Approved, Paid string }
	if err := json.Unmarshal(out, &ids); err != nil {
		t.Fatal(err, string(out))
	}
	check := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if err := db.QueryRow(ctx, sql, args...).Scan(&ok); err != nil || !ok {
			t.Fatal(sql, err)
		}
	}
	check("SELECT count(*)=$1 AND (SELECT count(*) FROM vendors)=$2 FROM bills", bills+10, vendors+7)
	check("SELECT NOT EXISTS(SELECT FROM vendors WHERE name IN ('PT Ditolak API','test'))")
	check(`SELECT b.id=$1 AND v.id=$2 AND v.code=$3 AND v.active AND v.name='PT Vendor Baru API'
 AND b.amount=2500000 AND b.tax_amount=275000 AND b.status='DRAFT'
 FROM bills b JOIN vendors v ON v.id=b.id_vendor WHERE b.bill_number=$4`, ids.ID, ids.VendorID, ids.VendorCode, ids.BillNumber)
	check(`SELECT status='APPROVED' AND approved_by='wizard' AND approved_at IS NOT NULL FROM bills WHERE id=$1`, ids.Approved)
	check(`SELECT count(*)=1 AND bool_and(t.status='DRAFT' AND t.transaction_date='2086-04-01' AND t.amount=555000 AND j.template_name='Tagihan Vendor')
 FROM transactions t JOIN journal_templates j ON j.id=t.id_journal_template WHERE t.source_document_type='BILL' AND t.source_document_id=$1`, ids.Approved)
	check("SELECT status='PAID' AND paid_at IS NOT NULL FROM bills WHERE id=$1", ids.Paid)
}
