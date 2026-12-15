package schema

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Exercise each historical transition in a savepoint before applying it to
// the empty baseline. Later migrations never see fixtures from earlier tests.
var migrationChecks = map[string]func(migrationCase){
	"V006": checkScopes, "V007": checkJournalOrder, "V008": checkFiscal,
	"V009": checkWithholding, "V010": checkSalesTax, "V012": checkAssets, "V017": checkTaxCodes,
	"V014": checkCloseRoles, "V023": checkCash,
}
var emptyChecks = map[string]string{
	"V009": "NOT EXISTS (SELECT FROM journal_templates WHERE template_name='Setor PPh Dipotong') AND NOT EXISTS (SELECT FROM tax_deadlines WHERE deadline_type='PPH_26_PAYMENT')",
	"V010": "NOT EXISTS (SELECT FROM chart_of_accounts) AND NOT EXISTS (SELECT FROM journal_templates WHERE template_name='Pemotongan PPh 23 oleh Pelanggan')",
	"V012": "NOT EXISTS (SELECT FROM chart_of_accounts) AND NOT EXISTS (SELECT FROM journal_templates WHERE template_name IN ('Pelepasan Aset Tetap','Penghapusan Aset Tetap'))",
	"V008": "NOT EXISTS (SELECT FROM chart_of_accounts)",
	"V014": "NOT EXISTS (SELECT FROM chart_of_accounts) AND (SELECT count(*) FROM alert_rules WHERE alert_type='LIABILITY_UNMOVED')=1",
	"V023": "NOT EXISTS (SELECT FROM chart_of_accounts WHERE is_cash_bank)",
}

type migrationCase struct {
	*testing.T
	tx  pgx.Tx
	sql string
}

func (m migrationCase) scenario(name string, fn func(migrationCase)) {
	m.Run(name, func(t *testing.T) {
		tx, err := m.tx.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(t.Context())
		fn(migrationCase{t, tx, m.sql})
	})
}

func (m migrationCase) lines(template string, want ...string) {
	m.Helper()
	var got []string
	err := m.tx.QueryRow(m.Context(), `SELECT array_agg(l.position||':'||l.account_hint||':'||l.formula ORDER BY l.line_order)
 FROM journal_template_lines l JOIN journal_templates t ON t.id=l.id_journal_template
 WHERE t.template_name=$1`, template).Scan(&got)
	if err != nil || !slices.Equal(got, want) {
		m.Fatalf("%s got %v want %v (%v)", template, got, want, err)
	}
}

const tokens = `INSERT INTO device_tokens(id,token_hash,id_user,client_id,scopes,expires_at)
 SELECT gen_random_uuid(),gen_random_uuid()::text,(SELECT id FROM users LIMIT 1),client,scope,now()+interval '1 day'
 FROM (VALUES ('device','tax-export:read,transactions:post'),('narrow','drafts:read')) t(client,scope)`

func (m migrationCase) exec(sql string, args ...any) {
	m.Helper()
	if _, err := m.tx.Exec(m.Context(), sql, args...); err != nil {
		m.Fatal(err)
	}
}

func (m migrationCase) verify(condition string) {
	m.Helper()
	var ok bool
	if err := m.tx.QueryRow(m.Context(), "SELECT "+condition).Scan(&ok); err != nil || !ok {
		m.Fatalf("failed: %s (%v)", condition, err)
	}
}

func (m migrationCase) rejects(sql, message string, args ...any) {
	m.Helper()
	ctx := m.Context()
	tx, err := m.tx.Begin(ctx)
	if err != nil {
		m.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, sql, args...); err == nil || !strings.Contains(err.Error(), message) {
		m.Fatalf("expected %q, got %v", message, err)
	}
}

// All ten @Convert(EncryptedStringConverter) fields at f06fd530.
// Java discovers these by reflection. Keep the inventory pinned here.
func checkEncryptedWidths(t *testing.T, tx pgx.Tx) {
	m := migrationCase{t, tx, ""}
	m.verify(`(SELECT count(*)=10 FROM (VALUES
 ('company_bank_accounts','account_number',255),('users','mfa_secret',512),
 ('employees','npwp',255),('employees','nik_ktp',255),('employees','bank_account_number',255),
 ('employees','bpjs_kesehatan_number',255),('employees','bpjs_ketenagakerjaan_number',255),
 ('tax_transaction_details','counterparty_nik',255),('vendors','npwp',255),('vendors','nik',255)
 ) AS required(table_name,column_name,width)
 JOIN information_schema.columns USING(table_name,column_name)
 WHERE table_schema='public' AND (character_maximum_length IS NULL OR character_maximum_length>=width))`)
}

func checkScopes(m migrationCase) {
	const all = "drafts:create,drafts:approve,drafts:read,analysis:read,analysis:write,transactions:post,data:import,bills:read,bills:create,bills:approve,tax-export:read,accounts:read,accounts:write,assets:read,assets:write,tax-filings:read,tax-filings:write"
	m.exec(`INSERT INTO users(id,username,password,full_name) VALUES(gen_random_uuid(),'v006-user','x','V006');
 INSERT INTO api_clients(client_id,client_secret_hash,name,scopes,id_user)
 SELECT client,'x',name,scopes,id FROM users CROSS JOIN (VALUES
 ('poster-1','poster','transactions:post'),('drafter-1','drafter','drafts:create,accounts:read'),
 ('reader-1','reader','analysis:read')) AS c(client,name,scopes) WHERE username='v006-user'`)
	for id, scopes := range map[string]string{"device-all": all, "device-tax": "tax-export:read", "device-analysis": "analysis:read", "poster-1": "transactions:post"} {
		m.exec("INSERT INTO device_tokens(id_user,token_hash,client_id,scopes) SELECT id,'x',$1,$2 FROM users WHERE username='v006-user'", id, scopes)
	}
	m.exec(m.sql)
	m.verify(`(SELECT count(*)=2 FROM information_schema.columns WHERE table_schema='public' AND column_name='scopes' AND table_name IN ('device_tokens','api_clients') AND character_maximum_length=2000)`)
	for table, clients := range map[string]map[string]string{
		"device_tokens": {
			"device-all":      all + ",payroll:write,tax-export:write,templates:read,templates:write,bank-recon:read,bank-recon:write",
			"device-tax":      "tax-export:read,payroll:write,tax-export:write",
			"device-analysis": "analysis:read",
			"poster-1":        "transactions:post",
		},
		"api_clients": {
			"poster-1":  "transactions:post,templates:read,accounts:read",
			"drafter-1": "drafts:create,accounts:read,templates:read",
			"reader-1":  "analysis:read",
		},
	} {
		for id, scope := range clients {
			var got []string
			if err := m.tx.QueryRow(m.Context(), "SELECT string_to_array(scopes,',') FROM "+table+" WHERE client_id=$1", id).Scan(&got); err != nil {
				m.Fatal(err)
			}
			want := strings.Split(scope, ",")
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				m.Errorf("%s %s got %v want %v", table, id, got, want)
			}
		}
	}
}

func checkJournalOrder(m migrationCase) {
	m.exec(`INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance) VALUES(gen_random_uuid(),'9.9.99','V007','ASSET','DEBIT');
 INSERT INTO journal_templates(id,template_name,category,cash_flow_category) VALUES(gen_random_uuid(),'V007','EXPENSE','OPERATING');
 INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description)
 SELECT gen_random_uuid(),DATE '2025-01-01',id,1,label FROM journal_templates CROSS JOIN (VALUES('posted'),('draft'),('letters')) d(label) WHERE template_name='V007';
 INSERT INTO journal_entries(id,journal_number,id_transaction,id_account,debit_amount,credit_amount,created_at)
 SELECT gen_random_uuid(),num,t.id,a.id,debit,0,DATE '2025-01-01'+time::time FROM transactions t
 JOIN (VALUES ('posted','JE-2025-0001-10','10:00:00',4),('posted','JE-2025-0003-02','09:00:00',1),
 ('posted','JE-2025-0001-02','10:00:00',2),('posted','JE-2025-0001-09','10:00:00',3),
 ('posted','JE-2025-0003-01','09:00:00',5),('posted','JE-2025-0001-01','10:00:00',6),
 ('draft',NULL,'10:00:03',30),('draft',NULL,'10:00:01',10),('draft',NULL,'10:00:02',20),
 ('letters','JRN-X-D','10:00:00',2),('letters','JRN-X-C','10:00:00',1)
 ) d(label,num,time,debit) ON d.label=t.description CROSS JOIN chart_of_accounts a`)
	m.exec(m.sql)
	for label, want := range map[string]string{"posted": "JE-2025-0001-01,JE-2025-0001-02,JE-2025-0001-09,JE-2025-0001-10,JE-2025-0003-01,JE-2025-0003-02", "draft": "10,20,30", "letters": "JRN-X-C,JRN-X-D"} {
		var got string
		var contiguous bool
		err := m.tx.QueryRow(m.Context(), `SELECT string_agg(coalesce(journal_number,debit_amount::int::text),',' ORDER BY line_order),
 min(line_order)=1 AND max(line_order)=count(*) AND count(distinct line_order)=count(*)
 FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction WHERE t.description=$1`, label).Scan(&got, &contiguous)
		if err != nil || got != want || !contiguous {
			m.Fatalf("%s got %s contiguous=%v (%v)", label, got, contiguous, err)
		}
	}
	m.verify("(SELECT is_nullable='NO' FROM information_schema.columns WHERE table_name='journal_entries' AND column_name='line_order')")
	for order, msg := range map[any]string{nil: "line_order", 0: "chk_je_line_order_positive", 1: "uk_je_transaction_line_order"} {
		m.rejects(`INSERT INTO journal_entries(id,id_transaction,id_account,debit_amount,credit_amount,line_order)
 SELECT gen_random_uuid(),t.id,a.id,1,0,$1 FROM transactions t CROSS JOIN chart_of_accounts a WHERE t.description='posted'`, msg, order)
	}
}

const chart = "INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance,level,is_header,active,is_permanent) SELECT gen_random_uuid(), v.* FROM (VALUES "
const liability = "('2.1','Liabilitas Jangka Pendek','LIABILITY','CREDIT',2,true,true,true)"

func checkCloseRoles(m migrationCase) {
	m.accounts(liability + ",('2.1.50','Hutang Lain','LIABILITY','CREDIT',3,false,true,true)")
	m.rejects(m.sql, `account code 2.1.50 is used by "Hutang Lain"`)
	m.exec("DELETE FROM chart_of_accounts WHERE account_code='2.1.50'")
	m.accounts(`('1.1.26','Kredit Pajak PPh 23','ASSET','DEBIT',3,false,true,true),
 ('1.1.25','PPN Masukan','ASSET','DEBIT',3,false,true,true)`)
	m.exec(m.sql)
	m.verify("(SELECT close_check_role='TAX_CREDIT' FROM chart_of_accounts WHERE account_code='1.1.26')")
	m.verify("(SELECT close_check_role IS NULL FROM chart_of_accounts WHERE account_code='1.1.25')")
	m.verify(`(SELECT c.account_name='Rekening Koran Pemegang Saham/Direksi' AND c.account_type='LIABILITY'
 AND c.normal_balance='CREDIT' AND c.level=3 AND c.close_check_role='SHAREHOLDER_CURRENT' AND p.account_code='2.1'
 FROM chart_of_accounts c JOIN chart_of_accounts p ON p.id=c.id_parent WHERE c.account_code='2.1.50')`)
	m.verify("(SELECT threshold::text='6.00' FROM alert_rules WHERE alert_type='LIABILITY_UNMOVED')")
	for code, role := range map[string]string{"2.1.50": "TAX_CREDIT", "2.1": "CLEARING"} {
		m.rejects("UPDATE chart_of_accounts SET close_check_role=$1 WHERE account_code=$2", "chk_coa_close_check_role", role, code)
	}
}

func checkCash(m migrationCase) {
	m.accounts(`('1.1','Aset Lancar','ASSET','DEBIT',2,true,true,true),
 ('1.1.01','Kas','ASSET','DEBIT',2,false,true,true),
 ('1.1.04','Piutang Usaha','ASSET','DEBIT',3,false,true,true),
 ('1.1.07','Sewa Dibayar Dimuka','ASSET','DEBIT',3,false,true,true),
 ('1.1.10','Piutang Lain','ASSET','DEBIT',3,false,true,true),
 ('1.1.11','Bank Lain','ASSET','DEBIT',3,false,false,true),
 ('4.1','Pendapatan','REVENUE','CREDIT',2,false,true,true),
 ('1.1.09','Bank Lainnya','ASSET','DEBIT',3,false,true,true)`)
	m.exec(`INSERT INTO company_bank_accounts(bank_name,account_number,account_name,id_account)
 SELECT 'Bank Mandiri','1234567890','PT Contoh',id FROM chart_of_accounts WHERE account_code='1.1.09'`)
	m.exec(m.sql)
	m.verify(`(SELECT count(*)=8 AND count(is_cash_bank)=8 AND bool_and(is_cash_bank=(account_code IN ('1.1.01','1.1.04','1.1.07','1.1.09'))) FROM chart_of_accounts)`)
	m.verify("(SELECT cash_bank_source='MIGRATED' FROM chart_of_accounts WHERE account_code='1.1.09')")
	m.verify("(SELECT cash_bank_source IS NULL FROM chart_of_accounts WHERE account_code='1.1.10')")
	for _, code := range []string{"1.1", "4.1"} {
		m.rejects("UPDATE chart_of_accounts SET is_cash_bank=true WHERE account_code=$1", "chk_coa_cash_bank_asset", code)
	}
}

func (m migrationCase) accounts(values string) {
	m.exec(chart + values + ") v")
}

func checkFiscal(m migrationCase) {
	const parents = `('3.2','Laba','EQUITY','CREDIT',2,true,true,true),('5','BEBAN','EXPENSE','DEBIT',1,true,true,true)`
	m.accounts("('2.1.25','Kas Kecil','ASSET','DEBIT',3,false,true,true)")
	m.rejects(m.sql, "2.1.25 (Kas Kecil, ASSET, leaf, DEBIT; expected Hutang PPh 26, LIABILITY, leaf, CREDIT)")
	m.exec("DELETE FROM chart_of_accounts")
	m.accounts("('2.1','Liabilitas','LIABILITY','CREDIT',2,true,true,true),('5','BEBAN','EXPENSE','DEBIT',1,true,true,true)")
	m.rejects(m.sql, "parent accounts for the seed accounts are missing: 3.2")
	m.exec("DELETE FROM chart_of_accounts")
	m.accounts(parents + ",('2.1','Liabilitas','LIABILITY','CREDIT',2,false,true,true)")
	m.rejects(m.sql, "leaf accounts would become parents of seed accounts: 2.1 (Liabilitas)")
	m.exec("UPDATE chart_of_accounts SET is_header=true WHERE account_code='2.1'")
	m.accounts("('5.8.04','Denda Milik Pemilik','EXPENSE','DEBIT',3,false,true,true)")
	m.rejects(m.sql, "5.8.04 (Denda Milik Pemilik, EXPENSE, leaf, DEBIT; expected Beban Tidak Dapat Dikurangkan, EXPENSE, leaf, DEBIT)")
	m.exec("DELETE FROM chart_of_accounts")
	m.accounts(parents + "," + liability + `,('5.1.01','Beban Gaji','EXPENSE','DEBIT',3,false,true,true),
 ('5.8.04','beban tidak dapat dikurangkan','EXPENSE','DEBIT',3,false,true,true)`)
	m.exec("INSERT INTO fiscal_adjustments(year,description,adjustment_category,adjustment_direction,amount) VALUES(2025,'Denda','PERMANENT','POSITIVE',1000)")
	m.exec(m.sql)
	m.verify(`(SELECT c.account_name='Hutang PPh 26' AND c.account_type='LIABILITY' AND c.normal_balance='CREDIT'
 AND c.level=3 AND NOT c.is_header AND c.fiscal_treatment IS NULL AND p.account_code='2.1'
 FROM chart_of_accounts c JOIN chart_of_accounts p ON p.id=c.id_parent WHERE c.account_code='2.1.25')`)
	m.verify(`(SELECT p.is_header AND p.account_code='5.8' FROM chart_of_accounts c JOIN chart_of_accounts p ON p.id=c.id_parent WHERE c.account_code='5.8.03')`)
	for code, condition := range map[string]string{
		"5.8.01": "fiscal_treatment='DEDUCTIBLE'", "5.8.02": "fiscal_treatment='DEDUCTIBLE'",
		"5.8.03": "fiscal_treatment='CONDITIONAL'", "5.8.04": "account_name='beban tidak dapat dikurangkan' AND fiscal_treatment IS NULL",
		"5.1.01": "fiscal_treatment IS NULL", "3.2.03": "normal_balance='DEBIT'", "2.1.40": "true",
	} {
		m.verify("(SELECT " + condition + " FROM chart_of_accounts WHERE account_code='" + code + "')")
	}
	m.verify("(SELECT status='CONFIRMED' AND source='MANUAL' AND amount=1000 FROM fiscal_adjustments WHERE year=2025)")
	m.verify("(SELECT count(*)=1 FROM tags t JOIN tag_types y ON y.id=t.id_tag_type WHERE t.code='NATURA' AND y.code='NATURA')")
	m.rejects("UPDATE chart_of_accounts SET fiscal_treatment='DEDUCTIBLE' WHERE account_code='2.1'", "chk_coa_fiscal_treatment_expense")
}
