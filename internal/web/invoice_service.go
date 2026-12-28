package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type invoiceRecord struct {
	ID, Number, Client, Project, Status, Transaction, Notes string
	Amount                                                  decimal.Decimal
	Sent, Paid                                              bool
}

func findInvoice(ctx context.Context, q queryer, key string, byNumber bool) (invoiceRecord, error) {
	var inv invoiceRecord
	column, description := "id", "Invoice not found"
	if byNumber {
		column, description = "invoice_number", "Invoice not found with number"
	}
	err := q.QueryRow(ctx, `SELECT id::text,invoice_number,id_client::text,coalesce(id_project::text,''),status,
 coalesce(id_transaction::text,''),coalesce(notes,''),amount,sent_at IS NOT NULL,paid_at IS NOT NULL
 FROM invoices WHERE `+column+"=$1", key).Scan(&inv.ID, &inv.Number, &inv.Client, &inv.Project, &inv.Status, &inv.Transaction, &inv.Notes, &inv.Amount, &inv.Sent, &inv.Paid)
	if errors.Is(err, pgx.ErrNoRows) {
		err = fmt.Errorf("%s: %s: %w", description, key, err)
	}
	return inv, err
}

// Java sums the pre-tax amounts of paid invoices, not payment receipts.
func paidInvoiceAmount(ctx context.Context, q queryer, client, project string) (decimal.Decimal, error) {
	var total decimal.Decimal
	err := q.QueryRow(ctx, `SELECT coalesce(sum(amount),0) FROM invoices WHERE status='PAID'
 AND ($1::uuid IS NULL OR id_client=$1) AND ($2::uuid IS NULL OR id_project=$2)`, nullableID(client), nullableID(project)).Scan(&total)
	return total, err
}
func nullableID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

const pastDueInvoice = "status='SENT' AND due_date<$1"

func overdueInvoices(ctx context.Context, q queryer, today time.Time) ([]obj, error) {
	return list(ctx, q, "SELECT id,invoice_number FROM invoices WHERE "+pastDueInvoice+" ORDER BY due_date,invoice_number", today)
}
func updateOverdueInvoices(ctx context.Context, tx pgx.Tx, today time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, "UPDATE invoices SET status='OVERDUE',updated_at=now() WHERE "+pastDueInvoice, today)
	return tag.RowsAffected(), err
}

type invoiceRule string

func (e invoiceRule) Error() string { return string(e) }

const (
	draftOnly        invoiceRule = "Only draft invoices can be edited"
	duplicateInvoice invoiceRule = "Invoice number already exists"
	notPayable       invoiceRule = "Only sent, overdue, or partial invoices can be marked as paid"
)

func invoicePayable(status string) bool {
	return status == "SENT" || status == "PARTIAL" || status == "OVERDUE"
}

// Lock before checking the status so competing approvals or payments cannot
// both act on a stale document. The caller owns the enclosing transaction.
func changeInvoice(ctx context.Context, tx pgx.Tx, num, action, user, transaction string) error {
	var id, status string
	if err := tx.QueryRow(ctx, "SELECT id::text,status FROM invoices WHERE invoice_number=$1 FOR UPDATE", num).Scan(&id, &status); err != nil {
		return err
	}
	switch action {
	case "send":
		if status != "DRAFT" {
			return invoiceRule("Only draft invoices can be sent")
		}
		if _, err := tx.Exec(ctx, "UPDATE invoices SET status='SENT',sent_at=now() WHERE id=$1", id); err != nil {
			return err
		}
		return billingDrafts(ctx, tx, "invoice", id, user)
	case "delete":
		if status != "DRAFT" && status != "CANCELLED" {
			return invoiceRule("Only draft or cancelled invoices can be deleted")
		}
		_, err := tx.Exec(ctx, "DELETE FROM invoices WHERE id=$1", id)
		return err
	case "cancel":
		if status == "PAID" {
			return invoiceRule("Paid invoices cannot be cancelled")
		}
		tag, err := tx.Exec(ctx, cancelDocumentSQL(true), id)
		if err == nil && tag.RowsAffected() != 1 {
			return conflict
		}
		return err
	case "mark-paid":
		if !invoicePayable(status) {
			return notPayable
		}
		var linked bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM balaka_accruals WHERE kind='invoice' AND document_id=$1)", id).Scan(&linked); err != nil || linked {
			return conflict
		}
		if transaction != "" {
			var posted bool
			if err := tx.QueryRow(ctx, "SELECT status='POSTED' AND source_document_id IS NULL FROM transactions WHERE id=$1 AND deleted_at IS NULL FOR SHARE", transaction).Scan(&posted); err != nil {
				return err
			}
			if !posted {
				return conflict
			}
		}
		_, err := tx.Exec(ctx, "UPDATE invoices SET status='PAID',paid_at=now(),id_transaction=coalesce($2::uuid,id_transaction) WHERE id=$1", id, nullableID(transaction))
		return err
	}
	return invalid
}

func invoicePayments(ctx context.Context, q queryer, id string) ([]obj, error) {
	return list(ctx, q, `SELECT payment_date AS date,amount::text,payment_method AS method,reference_number AS ref FROM invoice_payments WHERE id_invoice=$1 ORDER BY payment_date,created_at,id`, id)
}

func recordInvoicePayment(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	return recordPayment(ctx, tx, a, true)
}

func recordPayment(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs, invoice bool) error {
	doc, label, ready, readyLabel := "bill", "tagihan", "APPROVED", "Disetujui"
	if invoice {
		doc, label, ready, readyLabel = "invoice", "invoice", "SENT", "Terkirim"
	}
	sql := strings.NewReplacer("DOC", doc).Replace
	raw := value(a, "amount")
	if !money.MatchString(raw) || !dec(raw).IsPositive() {
		return invalid
	}
	var total, paid decimal.Decimal
	var status string
	if err := tx.QueryRow(ctx, sql("SELECT status,amount+tax_amount FROM DOCs WHERE id=$1 FOR UPDATE"), a["id"]).Scan(&status, &total); err != nil {
		return err
	}
	var linked bool
	if err := tx.QueryRow(ctx, sql("SELECT EXISTS(SELECT FROM balaka_accruals WHERE kind='DOC' AND document_id=$1)"), a["id"]).Scan(&linked); err != nil || linked {
		return conflict
	}
	if status != ready && status != "PARTIAL" && status != "OVERDUE" {
		return invoiceRule("Pembayaran hanya bisa dicatat untuk " + label + " berstatus " + readyLabel + ", Jatuh Tempo, atau Sebagian")
	}
	if err := tx.QueryRow(ctx, sql("SELECT coalesce(sum(amount),0) FROM DOC_payments WHERE id_DOC=$1"), a["id"]).Scan(&paid); err != nil {
		return err
	}
	first := paid.IsZero()
	paid = paid.Add(dec(raw))
	if paid.GreaterThan(total) {
		shown := paid.StringFixed(2)
		if first {
			shown = raw
		}
		return invoiceRule(fmt.Sprintf("Total pembayaran (Rp %s) melebihi total %s (Rp %s)", shown, label, total.StringFixed(2)))
	}
	if _, err := tx.Exec(ctx, sql(`INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number,notes)
 VALUES($1,$2::text::date,$3::text::numeric,$4,$5,$6)`), a["id"], a["date"], raw, a["method"], a["ref"], a["notes"]); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, sql(`UPDATE DOCs SET status=CASE WHEN $2 THEN 'PAID' ELSE 'PARTIAL' END,
 paid_at=CASE WHEN $2 THEN now() END WHERE id=$1`), a["id"], paid.Equal(total))
	return err
}
