package web

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type billingGroup struct {
	Account   string
	Base, Tax decimal.Decimal
	Mapped    bool
}

// Called inside the approval transaction after the guarded DRAFT update.
// A template failure rolls back both the status and every group already saved.
func billingDrafts(ctx context.Context, tx pgx.Tx, doc, id, user string) error {
	groups := `SELECT coalesce(l.id_expense_account::text,''),sum(l.amount),sum(l.tax_amount),l.id_expense_account IS NOT NULL
 FROM bill_lines l WHERE l.id_bill=$1 GROUP BY l.id_expense_account`
	config := `SELECT b.bill_date::text,b.bill_number,b.amount+b.tax_amount,c.id_payable_account::text,c.id_input_tax_account::text,t.id::text
 FROM bills b CROSS JOIN company_config c CROSS JOIN journal_templates t
 WHERE b.id=$1 AND t.template_name='Tagihan Vendor' AND t.active AND t.is_current_version AND t.deleted_at IS NULL`
	source, party, category, vat, baseKey, totalKey := "BILL", "HUTANG", "BEBAN", "PPN_MASUKAN", "expenseAmount", "apAmount"
	if doc == "bill" {
		var missing string
		// Packs without a bill template still support legacy free-text settlement.
		err := tx.QueryRow(ctx, `SELECT description FROM bill_lines
 WHERE id_bill=$1 AND id_expense_account IS NULL
 AND EXISTS (SELECT FROM journal_templates WHERE template_name='Tagihan Vendor')
 ORDER BY line_order LIMIT 1`, id).Scan(&missing)
		if err == nil {
			return invoiceRule("Baris tagihan '" + missing + "' belum memiliki Akun Beban")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	if doc == "invoice" {
		groups = `SELECT coalesce(p.id_sales_account::text,''),sum(l.amount),sum(l.tax_amount),l.id_product IS NOT NULL
 FROM invoice_lines l LEFT JOIN products p ON p.id=l.id_product WHERE l.id_invoice=$1
 GROUP BY p.id_sales_account,l.id_product IS NOT NULL`
		config = `SELECT i.invoice_date::text,i.invoice_number,i.amount+i.tax_amount,c.id_receivable_account::text,c.id_output_tax_account::text,t.id::text
 FROM invoices i CROSS JOIN company_config c CROSS JOIN journal_templates t
 WHERE i.id=$1 AND t.template_name='Pengakuan Pendapatan Invoice' AND t.active AND t.is_current_version AND t.deleted_at IS NULL`
		source, party, category, vat, baseKey, totalKey = "INVOICE", "PIUTANG", "PENDAPATAN", "PPN_KELUARAN", "revenueAmount", "arAmount"
	}
	rows, err := tx.Query(ctx, groups, id)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[billingGroup])
	if err != nil {
		return err
	}
	// Legacy free-text documents use the separate settlement workflow.
	if (doc == "invoice" && len(lines) == 0) || (len(lines) == 1 && !lines[0].Mapped) {
		return nil
	}
	if len(lines) == 0 {
		return invalid
	}
	var date, num, control, tax, template string
	var total decimal.Decimal
	if err := tx.QueryRow(ctx, config, id).Scan(&date, &num, &total, &control, &tax, &template); err != nil {
		return err
	}
	for _, g := range lines {
		if g.Account == "" {
			return invalid
		}
		amount := json.Number(g.Base.Add(g.Tax).String())
		in := posting{TemplateID: template, TransactionDate: date, Description: map[string]string{"INVOICE": "Invoice", "BILL": "Tagihan"}[source] + " " + num, Amount: amount,
			AccountSlots: map[string]string{party: control, category: g.Account, vat: tax},
			Variables:    map[string]json.Number{baseKey: json.Number(g.Base.String()), "ppnAmount": json.Number(g.Tax.String()), totalKey: amount}}
		if doc == "bill" {
			var name string
			if err := tx.QueryRow(ctx, "SELECT account_name FROM chart_of_accounts WHERE id=$1", g.Account).Scan(&name); err != nil {
				return err
			}
			in.Description += " - " + name
		}
		trx, err := createJournal(ctx, tx, in, user, "", false)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE transactions SET source_document_type=$1,source_document_id=$2 WHERE id=$3", source, id, trx); err != nil {
			return err
		}
		total = total.Sub(g.Base).Sub(g.Tax)
	}
	if !total.IsZero() {
		return invalid
	}
	return nil
}
