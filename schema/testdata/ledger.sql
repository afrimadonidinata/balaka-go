-- Synthetic ledger only. Never import production data into tests.
INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance)
VALUES (gen_random_uuid(),'TEST01','Cash','ASSET','DEBIT'),
       (gen_random_uuid(),'TEST02','Sales','REVENUE','CREDIT');
INSERT INTO journal_templates(id,template_name,category,cash_flow_category)
VALUES (gen_random_uuid(),'Fixture','INCOME','OPERATING');
INSERT INTO transactions(id,transaction_number,transaction_date,id_journal_template,amount,description,status,posted_at)
SELECT gen_random_uuid(),'TEST-1',DATE '2026-01-01',id,1234.57,'Fixture','POSTED',now()
FROM journal_templates WHERE template_name='Fixture';
INSERT INTO journal_entries(id,id_transaction,id_account,line_order,debit_amount,credit_amount,posted_at)
SELECT gen_random_uuid(),t.id,a.id,
       CASE WHEN account_code='TEST01' THEN 1 ELSE 2 END,
       CASE WHEN account_code='TEST01' THEN amount ELSE 0 END,
       CASE WHEN account_code='TEST02' THEN amount ELSE 0 END, now()
FROM transactions t CROSS JOIN chart_of_accounts a
WHERE transaction_number='TEST-1' AND account_code IN ('TEST01','TEST02');
