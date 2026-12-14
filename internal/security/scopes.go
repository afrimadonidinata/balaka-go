// Code generated from Java ApiScope at f06fd53. DO NOT EDIT.
package security

const AllScopes = "drafts:read,drafts:create,drafts:approve,analysis:read,analysis:write,transactions:post,templates:read,templates:write,data:import,bills:read,bills:create,bills:approve,tax-export:read,tax-export:write,payroll:write,accounts:read,accounts:write,assets:read,assets:write,tax-filings:read,tax-filings:write,withholding:read,withholding:write,sales-tax-chain:read,sales-tax-chain:write,evidence:read,close-checks:read,self-test:read,decisions:read,decisions:write,bank-recon:read,bank-recon:write"

var ScopePermissions = map[string][]string{
	"drafts:read":           {"DRAFT_VIEW"},
	"drafts:create":         {"TRANSACTION_CREATE"},
	"drafts:approve":        {"DRAFT_APPROVE", "DRAFT_REJECT"},
	"analysis:read":         {"REPORT_VIEW"},
	"analysis:write":        {"ANALYSIS_REPORT_CREATE"},
	"transactions:post":     {"TRANSACTION_CREATE", "TRANSACTION_DELETE", "TRANSACTION_EDIT", "TRANSACTION_POST", "TRANSACTION_PURGE", "TRANSACTION_VOID"},
	"templates:read":        {"TEMPLATE_VIEW"},
	"templates:write":       {"TEMPLATE_CREATE", "TEMPLATE_DELETE", "TEMPLATE_EDIT"},
	"data:import":           {"DATA_IMPORT"},
	"bills:read":            {"BILL_VIEW"},
	"bills:create":          {"BILL_CREATE"},
	"bills:approve":         {"BILL_APPROVE", "BILL_MARK_PAID"},
	"tax-export:read":       {"TAX_EXPORT"},
	"tax-export:write":      {"FISCAL_PERIOD_MANAGE"},
	"payroll:write":         {"EMPLOYEE_CREATE", "EMPLOYEE_EDIT", "PAYROLL_APPROVE", "PAYROLL_CANCEL", "PAYROLL_CREATE", "PAYROLL_POST", "SALARY_COMPONENT_MANAGE"},
	"accounts:read":         {"ACCOUNT_VIEW"},
	"accounts:write":        {"ACCOUNT_CREATE", "ACCOUNT_DELETE", "ACCOUNT_EDIT"},
	"assets:read":           {"ASSET_VIEW"},
	"assets:write":          {"ASSET_CREATE", "ASSET_DELETE", "ASSET_DEPRECIATE", "ASSET_EDIT"},
	"tax-filings:read":      {"TAX_CALENDAR_VIEW"},
	"tax-filings:write":     {"TAX_CALENDAR_MANAGE"},
	"withholding:read":      {"TAX_REPORT_VIEW"},
	"withholding:write":     {"TRANSACTION_CREATE", "TRANSACTION_DELETE", "TRANSACTION_POST", "VENDOR_CREATE", "VENDOR_EDIT"},
	"sales-tax-chain:read":  {"TAX_REPORT_VIEW"},
	"sales-tax-chain:write": {"INVOICE_EDIT", "TAX_EXPORT", "TRANSACTION_CREATE"},
	"evidence:read":         {"EVIDENCE_VIEW"},
	"close-checks:read":     {"FISCAL_PERIOD_VIEW"},
	"self-test:read":        {"TAX_REPORT_VIEW"},
	"decisions:read":        {"DECISION_VIEW"},
	"decisions:write":       {"DECISION_MANAGE"},
	"bank-recon:read":       {"BANK_RECONCILIATION_VIEW"},
	"bank-recon:write":      {"BANK_RECONCILIATION_COMPLETE", "BANK_RECONCILIATION_CONFIG", "BANK_RECONCILIATION_IMPORT", "BANK_RECONCILIATION_MATCH"},
}
