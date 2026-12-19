package web

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func init() {
	const scope = "withholding:write"
	registerEndpoint("POST /api/withholding/payees", scope, "VENDOR_CREATE", insertRow(`INSERT INTO vendors(code,name,payee_type,npwp,id_default_expense_account) VALUES(@code,@name,@payeeType,@npwp,@expenseAccountId::uuid)`))
	registerEndpoint("PUT /api/withholding/payees/{id}", scope, "VENDOR_EDIT", mutate(`UPDATE vendors SET code=@code,name=@name,payee_type=@payeeType,npwp=coalesce(@npwp,npwp),id_default_expense_account=coalesce(@expenseAccountId::uuid,id_default_expense_account) WHERE id=@id::uuid AND payee_type IS NOT NULL`))
	for _, kind := range []string{"payments", "deposits"} {
		path := "/api/withholding/" + kind
		table := "withholding_" + kind
		registerEndpoint("POST "+path, scope, "TRANSACTION_CREATE", func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
			return draftWithholding(ctx, tx, a, kind)
		})
		for action, perm := range map[string]string{"POST " + path + "/{id}/post": "TRANSACTION_POST", "DELETE " + path + "/{id}": "TRANSACTION_DELETE"} {
			registerEndpoint(action, scope, perm, perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
				var id string
				if e := tx.QueryRow(ctx, "SELECT id_transaction::text FROM "+table+" WHERE id=$1 FOR UPDATE", a["id"]).Scan(&id); e != nil {
					return e
				}
				if perm == "TRANSACTION_POST" {
					return postJournal(ctx, tx, id, value(a, "actor"))
				}
				if e := changeJournal(ctx, tx, id, value(a, "actor"), "delete", nil); e != nil {
					return e
				}
				return execute("DELETE FROM "+table+" WHERE id=@id::uuid")(ctx, tx, a)
			}))
		}
	}
}

// Use the same PPh 23 rates as taxVendor, but leave the journal in draft until approval.
func draftWithholding(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs, kind string) (any, error) {
	liability, e := taxAccount(ctx, tx, "2.1.21")
	if e != nil {
		return nil, e
	}
	var bank string
	if e = tx.QueryRow(ctx, `SELECT id::text FROM chart_of_accounts WHERE active AND is_cash_bank AND (id=$1 OR id IN(SELECT id_account FROM company_bank_accounts WHERE active AND id=$1))`, a["bankAccountId"]).Scan(&bank); e != nil {
		return nil, e
	}
	var in posting
	var sql string
	if kind == "payments" {
		var expense string
		var has bool
		if e = tx.QueryRow(ctx, `SELECT c.id::text,coalesce(v.npwp,'')<>'' FROM vendors v JOIN chart_of_accounts c ON c.id=coalesce($2::uuid,v.id_default_expense_account) WHERE v.id=$1 AND v.active AND v.payee_type='BADAN' AND c.account_type='EXPENSE' AND c.active`, a["vendorId"], a["expenseAccountId"]).Scan(&expense, &has); e != nil {
			return nil, e
		}
		rate := "4"
		if has {
			rate = "2"
		}
		gross := dec(value(a, "grossAmount"))
		tax := gross.Mul(dec(rate)).Shift(-2).Round(2)
		if !tax.IsPositive() {
			return nil, invalid
		}
		in = posting{TransactionDate: value(a, "paymentDate"), Description: value(a, "description"), Lines: []line{entry(expense, gross), entry(liability, tax.Neg()), entry(bank, tax.Sub(gross))}}
		a["has"], a["rate"], a["tax"] = has, rate, tax.String()
		sql = `INSERT INTO withholding_payments(id_vendor,id_transaction,treatment,tax_object_code,payment_date,gross_amount,dpp_amount,tax_rate,tax_amount,settled_amount,net_amount,has_tax_id,rate_basis,payment_method,reference_number)
 VALUES(@vendorId::uuid,@trx::uuid,'PPH_23',@taxObjectCode,@paymentDate::date,@grossAmount::numeric,@grossAmount::numeric,@rate::numeric,@tax::numeric,@grossAmount::numeric,@grossAmount::numeric-@tax::numeric,@has::bool,CASE WHEN @has::bool THEN 'STANDARD' ELSE 'NO_NPWP' END,'TRANSFER',@referenceNumber)`
	} else {
		amount := dec(value(a, "amount"))
		if value(a, "treatment") != "PPH_23" || !amount.IsPositive() {
			return nil, invalid
		}
		in = posting{TransactionDate: value(a, "depositDate"), Description: "Setoran PPh 23", Lines: []line{entry(liability, amount), entry(bank, amount.Neg())}}
		sql = `INSERT INTO withholding_deposits(id_transaction,treatment,period_year,period_month,amount,deposit_date,billing_code,ntpn) VALUES(@trx::uuid,@treatment,@year::int,@month::int,@amount::numeric,@depositDate::date,@billingCode,@ntpn)`
	}
	id, e := createJournal(ctx, tx, in, value(a, "actor"), "", true)
	if e != nil {
		return nil, e
	}
	a["trx"] = id
	return insertRow(sql)(ctx, tx, a)
}
