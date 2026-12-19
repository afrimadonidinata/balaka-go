package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"strings"
)

func init() {
	const manage = "FISCAL_PERIOD_MANAGE"
	const write = "tax-export:write"
	const taxEdit = "TAX_EXPORT TRANSACTION_EDIT"
	const adjustments = "/reports/rekonsiliasi-fiskal/adjustments"
	registerEndpoint("POST "+adjustments, "", manage, insertRow(`INSERT INTO fiscal_adjustments(year,description,adjustment_category,adjustment_direction,status,source,amount)
 SELECT @year::int,@description::text,@adjustmentCategory,@adjustmentDirection,'CONFIRMED','MANUAL',@amount::numeric WHERE @year::int BETWEEN 2000 AND 2100 AND trim(@description::text)<>''`))
	registerEndpoint("PUT /api/fiscal-adjustments/{id}", write, manage, mutate(`UPDATE fiscal_adjustments SET description=@description::text,adjustment_category=@adjustmentCategory,adjustment_direction=@adjustmentDirection,amount=@amount::numeric,updated_at=now() WHERE id=@id::uuid AND year=@year::int AND source='MANUAL' AND trim(@description::text)<>'' AND NOT EXISTS(SELECT FROM fiscal_adjustment_transactions WHERE id_fiscal_adjustment=@id::uuid)`))
	registerEndpoint("DELETE /api/fiscal-adjustments/loss-carryforward/{id}", write, manage, mutate("DELETE FROM fiscal_loss_carryforwards WHERE id=@id::uuid AND used_amount=0"))
	detail := insertRow(`INSERT INTO tax_transaction_details(id_transaction,tax_type,counterparty_name,faktur_number,faktur_date,dpp,ppn,tax_amount,tax_object_code)
 SELECT id,@taxType::text,@counterpartyName,@fakturNumber,@fakturDate::date,@dpp::numeric,@ppn::numeric,@taxAmount::numeric,@taxObjectCode FROM transactions WHERE id=@id::uuid AND status='POSTED' AND deleted_at IS NULL AND trim(@taxType::text)<>''`)
	for _, api := range []bool{false, true} {
		prefix, scope, adj, remove, ending, update, benefit, benefitWrite := "", "", adjustments, "POST ", "/delete", "POST ", "/transactions/{id}/benefits", ""
		if api {
			prefix, scope, adj, remove, ending, update, benefit, benefitWrite = "/api", write, "/api/fiscal-adjustments", "DELETE ", "", "PUT ", "/api/benefits-in-kind", "payroll:write"
		}
		registerEndpoint(remove+adj+"/{id}"+ending, scope, manage, mutate("DELETE FROM fiscal_adjustments WHERE id=@id::uuid"))
		registerEndpoint("POST "+adj+"/{id}/confirm", scope, manage, mutate("UPDATE fiscal_adjustments SET status='CONFIRMED',review_reason=NULL,updated_at=now() WHERE id=@id::uuid AND status='DRAFT'"))
		registerEndpoint("POST "+adj+"/generate", scope, manage, perform(generateAdjustments))
		registerEndpoint("POST "+benefit, benefitWrite, "PAYROLL_CREATE", insertRow(`INSERT INTO benefit_in_kind(id_transaction,id_employee,amount,description)
 SELECT id,@employeeId::uuid,@amount::numeric,@description FROM transactions WHERE id=coalesce(nullif(@id::text,''),@transactionId::text)::uuid AND status='POSTED' AND deleted_at IS NULL AND @amount::numeric>0`))
		if api {
			registerEndpoint("DELETE "+benefit+"/{id}", benefitWrite, "PAYROLL_CREATE", mutate("DELETE FROM benefit_in_kind WHERE id=@id::uuid AND id_payroll_detail IS NULL"))
		} else {
			registerEndpoint("POST "+benefit+"/{child}/delete", "", "PAYROLL_CREATE", mutate("DELETE FROM benefit_in_kind WHERE id=@child::uuid AND id_transaction=@id::uuid AND id_payroll_detail IS NULL"))
		}
		path := prefix + "/transactions/{id}/tax-details"
		bulk := "/transactions/tax-details/bulk"
		if api {
			scope = "transactions:post"
			bulk = "/api/tax-details/bulk"
		}
		registerEndpoint("POST "+path, scope, taxEdit, detail)
		registerEndpoint(update+path+"/{child}", scope, taxEdit, mutate(`UPDATE tax_transaction_details SET tax_type=@taxType::text,counterparty_name=@counterpartyName,updated_at=now() WHERE id=@child::uuid AND id_transaction=@id::uuid AND trim(@taxType::text)<>''`))
		registerEndpoint("DELETE "+path+"/{child}", scope, taxEdit, mutate("DELETE FROM tax_transaction_details WHERE id=@child::uuid AND id_transaction=@id::uuid"))
		registerEndpoint("POST "+bulk, scope, taxEdit, perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			var inputs []pgx.NamedArgs
			if api {
				items, _ := a["items"].([]any)
				for _, item := range items {
					row, _ := item.(map[string]any)
					fields, ok := row["detail"].(map[string]any)
					if !ok {
						return invalid
					}
					fields["id"] = row["transactionId"]
					inputs = append(inputs, fields)
				}
			} else {
				for k, v := range a {
					if id, ok := strings.CutPrefix(k, "taxType_"); ok && v != "" {
						inputs = append(inputs, pgx.NamedArgs{"id": id, "taxType": v, "counterpartyName": a["counterpartyName_"+id]})
					}
				}
			}
			if len(inputs) == 0 {
				return invalid
			}
			for _, row := range inputs {
				if _, err := detail(ctx, tx, row); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	const filings = "tax-filings:write"
	const cal = "TAX_CALENDAR_MANAGE"
	registerEndpoint("GET /api/tax-filings", "tax-filings:read", "TAX_CALENDAR_VIEW", readRows(`SELECT id,tax_type "taxType",period_year "year",period_month "month",status FROM tax_filings WHERE @year::int IS NULL OR period_year=@year::int ORDER BY period_year DESC,period_month DESC`))
	registerEndpoint("POST /api/tax-filings", filings, cal, insertRow(`INSERT INTO tax_filings(tax_type,period_year,period_month,status,notes)
 VALUES(@taxType,left(@period::text,4)::int,nullif(substring(@period::text from 6),'')::int,@status,@notes)`))
	registerEndpoint("PUT /api/tax-filings/{id}", filings, cal, mutate(`UPDATE tax_filings SET status=@status,notes=@notes,updated_at=now(),filed_date=@filedDate::date,bpe_number=@bpeNumber WHERE id=@id::uuid`))
	registerEndpoint("DELETE /api/tax-filings/{id}", filings, cal, mutate("DELETE FROM tax_filings WHERE id=@id::uuid AND status='NOT_FILED'"))
	registerEndpoint("DELETE /api/tax-filings/{id}/documents/{child}", filings, cal, mutate("DELETE FROM tax_documents WHERE id_tax_filing=@id::uuid AND id=@child::uuid"))
	registerEndpoint("POST /api/sales-tax-chain/invoices/{id}/faktur", "sales-tax-chain:write", "TAX_EXPORT INVOICE_EDIT", insertRow(`INSERT INTO tax_transaction_details(id_transaction,tax_type,faktur_number,faktur_date,transaction_code,dpp,ppn)
 SELECT id_transaction,'PPN_KELUARAN',@fakturNumber::text,@fakturDate::date,@transactionCode,@dpp::numeric,@ppn::numeric FROM invoices WHERE id=@id::uuid AND id_transaction IS NOT NULL AND @dpp::numeric>0 AND @ppn::numeric>=0 AND trim(@fakturNumber::text)<>''`))
	registerEndpoint("POST /api/sales-tax-chain/invoices/{id}/bupot", "sales-tax-chain:write", "TAX_EXPORT INVOICE_EDIT TRANSACTION_CREATE", insertRow(`INSERT INTO tax_transaction_details(id_transaction,tax_type,bupot_number,tax_object_code,gross_amount,tax_rate,tax_amount)
 SELECT id_transaction,'PPH_23',@bupotNumber::text,@taxObjectCode,@grossAmount::numeric,@taxRate::numeric,@taxAmount::numeric FROM invoices WHERE id=@id::uuid AND id_transaction IS NOT NULL AND trim(@bupotNumber::text)<>'' AND @taxAmount::numeric>0`))
}

// Keep confirmed adjustments intact when regenerating drafts from posting flags.
func generateAdjustments(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	year := value(a, "year")
	if len(year) != 4 {
		return invalid
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE fiscal_adjustments IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM fiscal_adjustments WHERE year=$1::text::int AND source='GENERATED' AND status='DRAFT' AND description LIKE 'Koreksi transaksi %'`, year); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH source_rows AS (
 SELECT gen_random_uuid() new_id,t.id trx,c.account_code,f.adjustment_category,f.adjustment_direction,f.pasal,abs(sum(j.debit_amount-j.credit_amount)) amount
 FROM transaction_fiscal_flags f JOIN transactions t ON t.id=f.id_transaction JOIN chart_of_accounts c ON c.id=f.id_account
 JOIN journal_entries j ON j.id_transaction=t.id AND j.id_account=c.id
 WHERE t.status='POSTED' AND t.deleted_at IS NULL AND j.deleted_at IS NULL AND extract(year FROM t.transaction_date)=$1::text::int
 AND NOT EXISTS(SELECT FROM fiscal_adjustment_transactions l JOIN fiscal_adjustments x ON x.id=l.id_fiscal_adjustment WHERE l.id_transaction=t.id AND x.account_code=c.account_code)
 GROUP BY t.id,c.account_code,f.adjustment_category,f.adjustment_direction,f.pasal HAVING abs(sum(j.debit_amount-j.credit_amount))>0),
 created AS (INSERT INTO fiscal_adjustments(id,year,description,account_code,adjustment_category,adjustment_direction,pasal,amount,status,source)
 SELECT new_id,$1::text::int,'Koreksi transaksi '||trx,account_code,adjustment_category,adjustment_direction,pasal,amount,'DRAFT','GENERATED' FROM source_rows RETURNING id)
 INSERT INTO fiscal_adjustment_transactions(id_fiscal_adjustment,id_transaction,amount) SELECT id,trx,amount FROM created JOIN source_rows ON new_id=id`, year)
	return err
}
