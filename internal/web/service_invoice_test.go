package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run after the controller fixture, reusing its project and the service
// created by the lifecycle test.
func checkServiceInvoice(t *testing.T, db *pgxpool.Pool, cfg Config) {
	t.Helper()
	ctx := t.Context()
	_, err := db.Exec(ctx, `UPDATE projects SET name='Digital Transformation Roadmap' WHERE code='PRJ-2024-003';
 INSERT INTO clients(code,name) VALUES('SVC-AUTO','Klien Otomatis'),('SVC-NONE','Klien Kosong'),('SVC-MAN','Klien Manual')`)
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	if out, err := exec.CommandContext(ctx, "node", "../../browser/service_invoices.mjs", srv.URL).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for name, query := range map[string]string{
		"manual":  `SELECT count(*)=1 AND bool_and(invoice_number='INV-MAN-47' AND status='DRAFT' AND amount=5000000 AND invoice_date=current_date AND due_date=current_date+30 AND invoices.notes='Catatan invoice manual' AND id_project IS NULL) FROM invoices JOIN clients c ON c.id=id_client WHERE c.code='SVC-MAN'`,
		"auto":    `SELECT count(*)=1 AND bool_and(invoice_number ~ ('^INV-'||to_char(current_date,'YYYYMM')||'-[0-9]{4}$') AND amount=7500000) FROM invoices JOIN clients c ON c.id=id_client WHERE c.code='SVC-AUTO'`,
		"invalid": `SELECT NOT EXISTS(SELECT FROM invoices JOIN clients c ON c.id=id_client WHERE c.code='SVC-NONE' OR invoices.notes='missing-client-47')`,
		"line":    `SELECT amount=6000000 AND tax_amount=660000 AND amount+tax_amount=6660000 FROM invoices WHERE invoice_number='INV-LINE-47'`,
		"updated": `SELECT amount=3250000 AND status='DRAFT' AND due_date=current_date+45 AND invoices.notes='Catatan diperbarui' AND c.code='PR' FROM invoices JOIN clients c ON c.id=id_client WHERE invoice_number='INV-EDIT-47'`,
		"sent":    `SELECT count(*)=1 AND bool_and(i.status='SENT' AND i.sent_at IS NOT NULL AND t.status='DRAFT' AND t.amount=4440000 AND t.description LIKE 'Invoice INV-SND-47%') FROM invoices i JOIN transactions t ON t.source_document_id=i.id AND t.source_document_type='INVOICE' WHERE invoice_number='INV-SND-47'`,
		"cancel":  `SELECT status='CANCELLED' FROM invoices WHERE invoice_number='INV-CAN-47'`,
		"delete":  `SELECT NOT EXISTS(SELECT FROM invoices WHERE invoice_number='INV-DEL-47')`,
	} {
		var ok bool
		if err := db.QueryRow(ctx, query).Scan(&ok); err != nil || !ok {
			t.Fatal(name, err)
		}
	}
}
