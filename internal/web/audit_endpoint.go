package web

func init() {
	const monthly = "extract(year from payment_date)=@year::int and extract(month from payment_date)=@month::int"
	const deposits = "period_year=@year::int and period_month=@month::int"
	const sales = `SELECT i.id,i.invoice_number,i.invoice_date,i.tax_amount,sum(d.ppn) reported FROM invoices i LEFT JOIN tax_transaction_details d ON d.id_transaction=i.id_transaction AND d.tax_type='PPN_KELUARAN' WHERE i.status IN ('SENT','PAID') AND i.tax_amount>0 AND `
	const evidence = `SELECT DISTINCT t.id,t.transaction_date,r.evidence_type,d.id document_id,d.original_filename FROM transactions t JOIN journal_entries j ON j.id_transaction=t.id AND j.deleted_at IS NULL
 JOIN evidence_requirements r ON (r.id_account=j.id_account OR r.id_journal_template=t.id_journal_template) AND t.amount>=coalesce(r.min_amount,0)
 LEFT JOIN documents d ON (d.id_transaction=t.id OR d.id_journal_entry=j.id) AND d.deleted_at IS NULL AND d.evidence_type=r.evidence_type
 WHERE t.status='POSTED' AND t.deleted_at IS NULL AND t.transaction_date BETWEEN @from::date AND @to::date`
	for group, queries := range map[string]map[string]string{
		"fixed-assets": {
			"":                         "SELECT * FROM fixed_assets ORDER BY asset_code",
			"/disposals":               "SELECT * FROM asset_disposals WHERE extract(year FROM disposal_date)=@year::int",
			"/verification":            "SELECT * FROM asset_verifications WHERE verification_year=@year::int",
			"/verification/exceptions": `SELECT a.id,a.asset_code,a.name,v.result FROM fixed_assets a LEFT JOIN asset_verifications v ON v.id_fixed_asset=a.id AND v.verification_year=@year::int WHERE a.status<>'DISPOSED' AND extract(year FROM a.purchase_date)<=@year::int AND v.result IS DISTINCT FROM 'FOUND'`,
			"/movement":                `SELECT a.id,a.asset_code,a.purchase_cost,coalesce(sum(e.depreciation_amount),0) depreciation FROM fixed_assets a LEFT JOIN depreciation_entries e ON e.id_fixed_asset=a.id AND e.status='POSTED' AND extract(year FROM e.period_end)=@year::int WHERE extract(year FROM a.purchase_date)<=@year::int AND (a.disposal_date IS NULL OR extract(year FROM a.disposal_date)>=@year::int) GROUP BY a.id`,
			"/register-movements":      "SELECT * FROM asset_movements WHERE extract(year FROM movement_date)=@year::int"},
		"withholding": {
			"/payees":                        "SELECT id,code,name,payee_type,active FROM vendors WHERE payee_type IS NOT NULL",
			"/payments":                      "SELECT * FROM withholding_payments WHERE " + monthly,
			"/deposits":                      "SELECT * FROM withholding_deposits WHERE " + deposits,
			"/masa-status":                   "SELECT treatment,sum(amount) outstanding FROM (SELECT treatment,tax_amount amount FROM withholding_payments p JOIN transactions t ON t.id=p.id_transaction AND t.status='POSTED' WHERE " + monthly + " UNION ALL SELECT treatment,-d.amount FROM withholding_deposits d JOIN transactions t ON t.id=d.id_transaction AND t.status='POSTED' WHERE " + deposits + ") payments GROUP BY treatment",
			"/undocumented-service-payments": "SELECT p.* FROM withholding_payments p LEFT JOIN tax_transaction_details d ON d.id=p.id_tax_detail WHERE d.bupot_number IS NULL AND " + monthly},
		"sales-tax-chain": {
			"/exceptions":     sales + "i.invoice_date<=@to::date GROUP BY i.id HAVING sum(d.ppn) IS DISTINCT FROM i.tax_amount",
			"/reconciliation": sales + "extract(year FROM i.invoice_date)=@year::int AND extract(month FROM i.invoice_date)=@month::int GROUP BY i.id"},
		"evidence": {
			"/requirements":            "SELECT * FROM evidence_requirements",
			"/contracts":               "SELECT * FROM contracts",
			"/index":                   evidence,
			"/gaps":                    evidence + " AND d.id IS NULL",
			"/bank-statements/missing": `SELECT id,bank_name FROM company_bank_accounts b WHERE active AND NOT EXISTS(SELECT FROM bank_statement_archives a WHERE a.id_bank_account=b.id AND a.period_month=date_trunc('month',@asOf::date-@graceDays::int)-interval '1 month' AND superseded_at IS NULL)`},
		"close-checks": {
			"":                     `SELECT status,count(*) quantity,sum(amount) amount FROM transactions WHERE deleted_at IS NULL AND transaction_date BETWEEN @from::date AND @to::date GROUP BY status`,
			"/unmoved-liabilities": `SELECT c.account_code,max(t.transaction_date) last_movement,sum(j.credit_amount-j.debit_amount) balance FROM chart_of_accounts c JOIN journal_entries j ON j.id_account=c.id JOIN transactions t ON t.id=j.id_transaction WHERE c.account_type='LIABILITY' AND t.transaction_date<=@asOf::date AND t.status='POSTED' AND j.deleted_at IS NULL GROUP BY c.id HAVING sum(j.credit_amount-j.debit_amount)<>0 AND max(t.transaction_date)<@asOf::date-interval '1 year'`,
			"/cut-off":             `SELECT id,transaction_date,created_at,amount FROM transactions WHERE deleted_at IS NULL AND transaction_date BETWEEN @from::date AND @to::date AND created_at::date>@to::date`,
			"/tax-credits":         `SELECT d.id,d.tax_type,d.tax_amount,d.bupot_number FROM tax_transaction_details d JOIN transactions t ON t.id=d.id_transaction WHERE t.status='POSTED' AND extract(year FROM t.transaction_date)=@returnYear::int AND t.transaction_date<=@asOf::date AND d.tax_type IN ('PPH_22','PPH_23','PPH_25')`},
	} {
		scope, perm := group+":read", "TAX_REPORT_VIEW"
		switch group {
		case "fixed-assets":
			scope, perm = "assets:read", "ASSET_VIEW"
		case "evidence":
			perm = "EVIDENCE_VIEW"
		case "close-checks":
			perm = "FISCAL_PERIOD_VIEW"
		}
		for suffix, query := range queries {
			registerEndpoint("GET /api/"+group+suffix, scope, perm, readRows(query))
		}
	}
}
