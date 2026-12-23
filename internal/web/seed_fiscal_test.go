package web

import (
	"testing"
)

// SeedPackFiscalAccountsTest checks the imported COPY data, including
// relationships that the Java CSV represents with account codes.
func checkFiscalSeed(t *testing.T, f *authFixture, pack string) {
	check := func(label, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %q, want %q", label, got, want)
		}
	}
	accounts := map[string]string{
		"2.1.25": "Hutang PPh 26|LIABILITY|",
		"2.1.21": "Hutang PPh 23|LIABILITY|",
		"5.8.01": "Beban Bonus|EXPENSE|DEDUCTIBLE",
		"5.8.02": "Beban THR|EXPENSE|DEDUCTIBLE",
		"5.8.03": "Beban Natura/Kenikmatan|EXPENSE|CONDITIONAL",
		"5.8.04": "Beban Tidak Dapat Dikurangkan|EXPENSE|NON_DEDUCTIBLE",
		"2.1.50": "Rekening Koran Pemegang Saham/Direksi|LIABILITY|",
	}
	rent := "1"
	if pack == "campus" {
		rent = "0"
		check("campus dividends", f.scalar("SELECT count(*)::text FROM chart_of_accounts WHERE account_code IN ('2.1.40','3.2.03')"), "0")
	} else {
		accounts["2.1.40"] = "Hutang Dividen|LIABILITY|"
		accounts["3.2.03"] = "Dividen|EQUITY|"
	}
	for code, want := range accounts {
		check(code, f.scalar(`SELECT account_name||'|'||account_type||'|'||coalesce(fiscal_treatment,'') FROM chart_of_accounts WHERE account_code=$1`, code), want)
	}
	cash := "1.1.01,1.1.02,1.1.03"
	if pack == "online-seller" {
		cash += ",1.1.04,1.1.05,1.1.06,1.1.08"
	}
	check("cash", f.scalar(`SELECT string_agg(account_code,',' ORDER BY account_code) FROM chart_of_accounts WHERE is_cash_bank`), cash)
	check("closing roles", f.scalar(`SELECT string_agg(account_code||'='||close_check_role,',' ORDER BY account_code) FROM chart_of_accounts WHERE close_check_role IS NOT NULL`), "1.1.26=TAX_CREDIT,2.1.50=SHAREHOLDER_CURRENT")
	check("other expenses", f.scalar(`SELECT string_agg(account_name,',') FROM chart_of_accounts WHERE self_test_role='OTHER_EXPENSE'`), "Beban Operasional Lainnya")
	check("rental", f.scalar(`SELECT count(*)::text FROM chart_of_accounts WHERE self_test_role='RENT_PPH42'`), rent)
	check("service withholding", f.scalar(`SELECT (count(*)>0)::text FROM chart_of_accounts WHERE self_test_role='SERVICE_PPH23'`), "true")
	check("invalid roles or classifications", f.scalar(`WITH accounts AS (
 SELECT a.*,account_type='EXPENSE' AND NOT EXISTS(SELECT FROM chart_of_accounts c WHERE c.id_parent=a.id) AS leaf_expense
 FROM chart_of_accounts a)
 SELECT coalesce(string_agg(account_code,','),'') FROM accounts
 WHERE (fiscal_treatment IS NOT NULL)<>leaf_expense OR (service_expense IS NOT NULL)<>leaf_expense
 OR (self_test_role IS NOT NULL AND NOT leaf_expense)
 OR (self_test_role IN ('SERVICE_PPH23','RENT_PPH42') AND service_expense IS NOT TRUE)
 OR (self_test_role='RENT_PPH42' AND account_name NOT LIKE '%Sewa%')
 OR (account_code IN ('1.1.10','1.1.15','1.1.25','1.1.26') AND is_cash_bank IS DISTINCT FROM false)
 OR (id_parent IS NOT NULL AND NOT EXISTS(SELECT FROM chart_of_accounts p WHERE p.id=accounts.id_parent))`), "")
	for name, want := range map[string]string{
		"Hutang PPh 21":          "LIABILITY",
		"Beban Jasa Profesional": "EXPENSE:true",
		"Laba Penjualan Aset":    "REVENUE",
		"Rugi Penjualan Aset":    "EXPENSE:DEDUCTIBLE",
		"Kredit Pajak PPh 23":    "ASSET:1.1.26:1.1:DEBIT",
	} {
		check(name, f.scalar(`SELECT coalesce(string_agg(concat_ws(':',a.account_type,
 CASE WHEN a.account_name='Beban Jasa Profesional' THEN a.service_expense::text
 WHEN a.account_name='Rugi Penjualan Aset' THEN a.fiscal_treatment
 WHEN a.account_name='Kredit Pajak PPh 23' THEN concat_ws(':',a.account_code,p.account_code,a.normal_balance) END),','),'')
 FROM chart_of_accounts a LEFT JOIN chart_of_accounts p ON p.id=a.id_parent WHERE a.account_name=$1`, name), want)
	}
	checkFiscalTemplates(t, f)
}

func checkFiscalTemplates(t *testing.T, f *authFixture) {
	for name, count := range map[string]string{
		"Pembayaran dengan Pemotongan PPh": "3", "Setor PPh Dipotong": "2",
		"Pemotongan PPh 23 oleh Pelanggan": "2", "Pelepasan Aset Tetap": "5", "Penghapusan Aset Tetap": "3",
	} {
		got := f.scalar(`SELECT count(*)::text FROM journal_templates jt JOIN journal_template_lines l ON l.id_journal_template=jt.id
 WHERE jt.template_name=$1 AND NOT jt.is_system AND jt.active AND jt.version=1 AND jt.usage_count=0
 AND (SELECT count(*) FROM journal_templates WHERE template_name=$1)=1`, name)
		if got != count {
			t.Errorf("%s: got %s lines, want %s", name, got, count)
		}
	}
	const depreciation = "AKUM_PENYUSUTAN|DEBIT|accumulatedDepreciation|Hapus akumulasi penyusutan"
	const loss = "RUGI_PELEPASAN|DEBIT|lossOnDisposal|Rugi pelepasan aset"
	const cost = "ASET_TETAP|CREDIT|assetCost|Hapus nilai perolehan aset"
	for name, lines := range map[string][]string{
		"Pemotongan PPh 23 oleh Pelanggan": {"KREDIT_PPH23|DEBIT|amount|Kredit Pajak PPh 23", "PIUTANG|CREDIT|amount|Piutang usaha"},
		"Pelepasan Aset Tetap":             {"KAS_PENERIMAAN|DEBIT|disposalProceeds|Hasil penjualan aset", depreciation, loss, cost, "LABA_PELEPASAN|CREDIT|gainOnDisposal|Laba pelepasan aset"},
		"Penghapusan Aset Tetap":           {depreciation, loss, cost},
	} {
		for i, line := range lines {
			got := f.scalar(`SELECT concat_ws('|',l.account_hint,l.position,l.formula,l.description)
 FROM journal_template_lines l JOIN journal_templates jt ON jt.id=l.id_journal_template
 WHERE jt.template_name=$1 AND l.line_order=$2 AND l.id_account IS NULL`, name, i+1)
			if got != line {
				t.Errorf("%s line %d: got %q, want %q", name, i+1, got, line)
			}
		}
	}
}
