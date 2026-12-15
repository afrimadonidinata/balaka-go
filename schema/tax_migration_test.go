package schema

import (
	"strings"

	"github.com/jackc/pgx/v5"
)

func checkWithholding(m migrationCase) {
	m.accounts("('5.1','Beban','EXPENSE','DEBIT',2,false,true,false)")
	m.exec(`INSERT INTO vendors(code,name,npwp,nik) VALUES('V-1','Vendor','0123456789012345','3174012345678901');
 INSERT INTO tax_deadlines(name,deadline_type,due_day,use_last_day_of_month,reminder_days_before,active)
 SELECT 'Setor PPh 23','PPH_23_PAYMENT',15,false,7,true WHERE NOT EXISTS(SELECT FROM tax_deadlines)`)
	m.exec(tokens)
	m.scenario("reserved", func(m migrationCase) {
		m.exec("INSERT INTO journal_templates(id,template_name,category,cash_flow_category) VALUES(gen_random_uuid(),'Setor PPh Dipotong','PAYMENT','OPERATING')")
		m.rejects(m.sql, "reserved for withholding")
	})
	m.exec(m.sql)
	m.verify("(SELECT npwp='0123456789012345' AND nik='3174012345678901' AND payee_type IS NULL AND default_withholding IS NULL FROM vendors WHERE code='V-1')")
	m.verify("(SELECT service_expense IS NULL FROM chart_of_accounts WHERE account_code='5.1')")
	m.verify("(SELECT name='Setor PPh 26' AND due_day=15 AND NOT use_last_day_of_month AND active FROM tax_deadlines WHERE deadline_type='PPH_26_PAYMENT')")
	m.lines("Pembayaran dengan Pemotongan PPh", "DEBIT:BEBAN:settledAmount", "CREDIT:BANK:netAmount", "CREDIT:HUTANG_PPH:taxAmount")
	m.verify("(SELECT NOT is_system FROM journal_templates WHERE template_name='Setor PPh Dipotong')")
	m.verify("(SELECT scopes='tax-export:read,transactions:post,withholding:read,withholding:write' FROM device_tokens WHERE client_id='device')")
	m.verify("(SELECT scopes='drafts:read' FROM device_tokens WHERE client_id='narrow')")
}

func checkSalesTax(m migrationCase) {
	m.accounts("('1.1','Aset Lancar','ASSET','DEBIT',2,true,true,true)")
	m.scenario("existing", func(m migrationCase) {
		m.accounts("('1.1.77','Kredit Pajak PPh 23','ASSET','DEBIT',3,false,true,true)")
		m.exec(m.sql)
		m.verify("(SELECT account_code='1.1.77' FROM chart_of_accounts WHERE account_name='Kredit Pajak PPh 23')")
	})
	m.scenario("code", func(m migrationCase) {
		m.accounts("('1.1.26','Akun Lain','ASSET','DEBIT',3,false,true,true)")
		m.rejects(m.sql, "1.1.26 is used by")
	})
	m.scenario("template", func(m migrationCase) {
		m.exec("INSERT INTO journal_templates(id,template_name,category,cash_flow_category) VALUES(gen_random_uuid(),'Pemotongan PPh 23 oleh Pelanggan','RECEIPT','OPERATING')")
		m.rejects(m.sql, "already in use")
	})
	m.exec(`INSERT INTO clients(id,code,name) VALUES(gen_random_uuid(),'C-1','Klien');
 INSERT INTO invoices(id,invoice_number,id_client,invoice_date,due_date,amount,status)
 SELECT gen_random_uuid(),'INV-1',id,'2026-01-01','2026-02-01',1000,'PARTIAL' FROM clients WHERE code='C-1';
 INSERT INTO invoice_payments(id,id_invoice,payment_date,amount,payment_method)
 SELECT gen_random_uuid(),id,'2026-01-10',500,'TRANSFER' FROM invoices WHERE invoice_number='INV-1'`)
	m.exec(tokens)
	m.exec(m.sql)
	m.verify("(SELECT pph23_withheld=0 FROM invoice_payments)")
	m.verify("(SELECT account_code='1.1.26' FROM chart_of_accounts WHERE account_name='Kredit Pajak PPh 23')")
	m.lines("Pemotongan PPh 23 oleh Pelanggan", "DEBIT:KREDIT_PPH23:amount", "CREDIT:PIUTANG:amount")
	m.verify("(SELECT scopes='tax-export:read,transactions:post,sales-tax-chain:read,sales-tax-chain:write' FROM device_tokens WHERE client_id='device')")
	m.verify("(SELECT scopes='drafts:read' FROM device_tokens WHERE client_id='narrow')")
	m.rejects("UPDATE invoice_payments SET pph23_withheld=amount+1", "chk_invoice_payment_pph23")
}

func checkTaxCodes(m migrationCase) {
	m.exec(`INSERT INTO journal_templates(id,template_name,category,cash_flow_category) VALUES(gen_random_uuid(),'V017','EXPENSE','OPERATING');
 INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description)
 SELECT gen_random_uuid(),'2025-01-01',id,1,'V017' FROM journal_templates WHERE template_name='V017'`)
	m.scenario("ambiguous", func(m migrationCase) {
		m.exec(`INSERT INTO tax_transaction_details(id_transaction,tax_object_code)
 SELECT id,code FROM transactions CROSS JOIN (VALUES('24-104-99'),('24-104-04')) c(code);
 INSERT INTO vendors(code,name,default_tax_object_code) VALUES('V017-A','A','21-100-09'),('V017-B','B','21-100-09')`)
		ctx := m.Context()
		err := pgx.BeginFunc(ctx, m.tx, func(tx pgx.Tx) error {
			return applyMigration(ctx, tx, 17, "V017__tax_object_codes_coretax.sql", []byte(m.sql))
		})
		if err == nil || !strings.Contains(err.Error(), "tax_transaction_details: 1, vendors.default_tax_object_code: 2, withholding_payments: 0") || !strings.Contains(err.Error(), "21-100-07/18/19/20") {
			m.Fatalf("expected ambiguous code counts and recoding instructions, got %v", err)
		}
		m.verify("(SELECT string_agg(tax_object_code,',' ORDER BY tax_object_code)='24-104-04,24-104-99' FROM tax_transaction_details)")
		m.verify("(SELECT max(version::int)=16 FROM flyway_schema_history WHERE success)")
	})
	// Independent expectations from V017TaxObjectCodeMigrationTest, including cycles and unknowns.
	m.exec(`CREATE TEMP TABLE remap(old_code text PRIMARY KEY,expected text) ON COMMIT DROP;
 INSERT INTO remap VALUES
 ('24-104-04', '24-104-06'),
 ('24-104-05', '24-104-04'),
 ('24-104-06', '24-104-05'),
 ('24-104-07', '24-104-10'),
 ('24-104-10', '24-104-18'),
 ('24-104-14', '24-104-29'),
 ('24-104-16', '24-104-31'),
 ('24-104-21', '24-104-39'),
 ('24-104-22', '24-104-36'),
 ('24-104-34', '24-104-28'),
 ('24-100-09', '24-100-02'),
 ('28-409-01', '28-403-02'),
 ('28-409-07', '28-409-22'),
 ('28-409-08', '28-409-24'),
 ('28-409-09', '28-409-27'),
 ('27-100-99', '27-104-01'),
 ('24-104-01', '24-104-01'),
 ('24-100-02', '24-100-02'),
 ('28-423-01', '28-423-01'),
 ('99-999-99', '99-999-99');
 INSERT INTO tax_transaction_details(id_transaction,tax_object_code) SELECT id,old_code FROM transactions CROSS JOIN remap;
 INSERT INTO vendors(code,name,default_tax_object_code) SELECT 'V017-'||old_code,'Vendor '||old_code,old_code FROM remap;
 INSERT INTO vendors(code,name) VALUES('V017-NULL','No code')`)
	m.exec(m.sql)
	m.verify("(SELECT count(*)=20 AND bool_and(default_tax_object_code IS NOT DISTINCT FROM expected) FROM remap JOIN vendors ON code='V017-'||old_code)")
	m.verify("(SELECT array_agg(tax_object_code::text ORDER BY tax_object_code) FROM tax_transaction_details)=(SELECT array_agg(expected ORDER BY expected) FROM remap)")
	m.verify("(SELECT default_tax_object_code IS NULL FROM vendors WHERE code='V017-NULL')")
}
