package schema

func checkAssets(m migrationCase) {
	m.accounts(`('4.2','Pendapatan Lain-lain','REVENUE','CREDIT',2,true,true,true),
 ('5.2','Beban Lain-lain','EXPENSE','DEBIT',2,true,true,true),
 ('5.8.04','Beban Tidak Dapat Dikurangkan','EXPENSE','DEBIT',2,false,true,true),
 ('1.2.01','Peralatan','ASSET','DEBIT',2,false,true,true),
 ('1.2.02','Akum','ASSET','CREDIT',2,false,true,true),
 ('5.1.12','Beban Penyusutan','EXPENSE','DEBIT',2,false,true,true)`)
	m.scenario("next-code", func(m migrationCase) {
		m.accounts(`('4.2.01','Pendapatan Bunga','REVENUE','CREDIT',2,false,true,true),
 ('4.2.02','Akun Lain','REVENUE','CREDIT',2,false,true,true),
 ('5.2.09','Beban Bank','EXPENSE','DEBIT',2,false,true,true)`)
		m.exec(m.sql)
		m.disposalCodes("4.2.03", "5.2.10")
		m.verify("(SELECT account_name='Akun Lain' FROM chart_of_accounts WHERE account_code='4.2.02')")
	})
	m.scenario("existing", func(m migrationCase) {
		m.accounts(`('7.1.09','Laba Penjualan Aset','REVENUE','CREDIT',2,false,true,true),
 ('8.1.09','Rugi Penjualan Aset','EXPENSE','DEBIT',2,false,true,true)`)
		m.exec(m.sql)
		m.disposalCodes("7.1.09", "8.1.09")
	})
	for _, tc := range []struct{ name, change, message string }{
		{"income", "DELETE FROM chart_of_accounts WHERE account_code='4.2'", `needs one deepest REVENUE header account named "Pendapatan Lain-lain" as parent, found 0`},
		{"ambiguous", chart + "('7.2','Pendapatan Lain-Lain','REVENUE','CREDIT',2,true,true,true)) v", "found 2: 4.2 Pendapatan Lain-lain, 7.2 Pendapatan Lain-Lain"},
		{"template", "INSERT INTO journal_templates(id,template_name,category,cash_flow_category) VALUES(gen_random_uuid(),'Pelepasan Aset Tetap','INCOME','INVESTING')", "already in use"},
		{"expense", "DELETE FROM chart_of_accounts WHERE account_code='5.2'", `needs one deepest EXPENSE header account named "Beban Lain-lain" as parent, found 0`},
		{"deduction", "DELETE FROM chart_of_accounts WHERE account_code='5.8.04'", "Beban Tidak Dapat Dikurangkan"},
	} {
		m.scenario(tc.name, func(m migrationCase) { m.exec(tc.change); m.rejects(m.sql, tc.message) })
	}

	m.exec(`INSERT INTO asset_categories(id,code,name,depreciation_method,useful_life_months,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account)
 VALUES(gen_random_uuid(),'K','Komputer','STRAIGHT_LINE',48,
 (SELECT id FROM chart_of_accounts WHERE account_code='1.2.01'),
 (SELECT id FROM chart_of_accounts WHERE account_code='1.2.02'),
 (SELECT id FROM chart_of_accounts WHERE account_code='5.1.12'));
 INSERT INTO fixed_assets(id,asset_code,name,id_category,purchase_date,purchase_cost,depreciation_start_date,book_value,
 id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account,location,serial_number)
 SELECT gen_random_uuid(),'OLD-1','Lama',id,'2020-01-01',1000,'2020-01-01',1000,
 id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account,'Kantor','SN-OLD' FROM asset_categories WHERE code='K'`)
	m.exec(m.sql)
	m.verify(`(SELECT asset_code='OLD-1' AND location='Kantor' AND serial_number='SN-OLD'
 AND (brand,model,custodian,asset_condition,last_verified_date,id_photo_document) IS NULL FROM fixed_assets)`)
	m.verify("(SELECT account_code='4.2.01' FROM chart_of_accounts WHERE account_name='Laba Penjualan Aset')")
	m.verify("(SELECT fiscal_treatment='DEDUCTIBLE' FROM chart_of_accounts WHERE account_name='Rugi Penjualan Aset')")
	m.lines("Pelepasan Aset Tetap", "DEBIT:KAS_PENERIMAAN:disposalProceeds", "DEBIT:AKUM_PENYUSUTAN:accumulatedDepreciation", "DEBIT:RUGI_PELEPASAN:lossOnDisposal", "CREDIT:ASET_TETAP:assetCost", "CREDIT:LABA_PELEPASAN:gainOnDisposal")
	m.lines("Penghapusan Aset Tetap", "DEBIT:AKUM_PENYUSUTAN:accumulatedDepreciation", "DEBIT:RUGI_PELEPASAN:lossOnDisposal", "CREDIT:ASET_TETAP:assetCost")
	m.scenario("condition", func(m migrationCase) {
		m.exec("UPDATE fixed_assets SET disposal_type='GIFTED'")
		m.rejects("UPDATE fixed_assets SET disposal_type='NOPE'", "chk_disposal_type")
		m.rejects("UPDATE fixed_assets SET asset_condition='NOPE'", "chk_asset_condition")
	})
	const disposal = `INSERT INTO asset_disposals(id,record_number,id_fixed_asset,disposal_type,disposal_date,reason,proceeds,
 purchase_cost,accumulated_depreciation,book_value,gain_loss,id_proceeds_account,status,created_by)
 SELECT gen_random_uuid(),$1,id,$2,'2026-01-01','r',$3,100,0,100,$4,NULL,$5,'tester' FROM fixed_assets WHERE asset_code='OLD-1'`
	m.exec(disposal, "D-1", "WRITTEN_OFF", 0, -100, "DRAFT")
	m.rejects(disposal, "uk_asset_disposal_active", "D-2", "WRITTEN_OFF", 0, -100, "POSTED")
	m.rejects(disposal, "chk_asset_disposal_gain_loss", "D-3", "WRITTEN_OFF", 0, -99, "CANCELLED")
	m.rejects(disposal, "chk_asset_disposal_sale", "D-4", "SOLD", 10, -90, "CANCELLED")
	m.rejects(disposal, "chk_asset_disposal_sale", "D-5", "GIFTED", 10, -90, "CANCELLED")
	m.exec(disposal, "D-6", "WRITTEN_OFF", 0, -100, "CANCELLED")
	m.verify("(SELECT count(*)=2 FROM asset_disposals)")
}

func (m migrationCase) disposalCodes(gain, loss string) {
	m.verify("(SELECT account_code='" + gain + "' FROM chart_of_accounts WHERE account_name='Laba Penjualan Aset')")
	m.verify("(SELECT account_code='" + loss + "' FROM chart_of_accounts WHERE account_name='Rugi Penjualan Aset')")
}
