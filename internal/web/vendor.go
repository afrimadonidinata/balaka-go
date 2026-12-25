package web

import (
	"net/http"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

var vendorGroups = []struct {
	Title  string
	Fields []partyField
}{
	{"Identitas", []partyField{{"code", "Kode", "text", 50}, {"name", "Nama", "text", 255}, {"address", "Alamat", "textarea", 0}}},
	{"Kontak", []partyField{{"contactPerson", "Kontak", "text", 255}, {"phone", "Telepon", "tel", 50}, {"email", "Email", "email", 255}}},
	{"Pembayaran", []partyField{{"paymentTermDays", "Termin Pembayaran", "number", 10}, {"defaultExpenseAccount", "Akun Beban Default", "select", 0}, {"bankName", "Bank", "text", 100}, {"bankAccountNumber", "Nomor Rekening", "text", 50}, {"bankAccountName", "Atas Nama", "text", 255}}},
	{"Pajak dan catatan", []partyField{{"npwp", "NPWP", "text", 20}, {"nitku", "NITKU", "text", 22}, {"notes", "Catatan", "textarea", 0}}},
}

const vendorByCode = `SELECT v.code,v.name,v.contact_person "contactPerson",v.email,v.phone,v.payment_term_days::text "paymentTermDays",v.address,v.npwp,v.nitku,v.bank_name "bankName",v.bank_account_number "bankAccountNumber",v.bank_account_name "bankAccountName",v.notes,v.active,
 v.id_default_expense_account "defaultExpenseAccount",a.account_code||' - '||a.account_name expense
 FROM vendors v LEFT JOIN chart_of_accounts a ON a.id=v.id_default_expense_account WHERE v.code=$1`

func (s *Server) saveVendor(r *http.Request, original string, v obj) error {
	npwp := v["npwp"].(string)
	if npwp != "" {
		var err error
		npwp, err = security.Seal(s.cfg.Key, npwp)
		if err != nil {
			return err
		}
	}
	args := pgx.NamedArgs{}
	for key, val := range v {
		args[key] = val
	}
	args["npwp"] = npwp
	const columns = `(code,name,contact_person,email,phone,payment_term_days,address,npwp,nitku,bank_name,bank_account_number,bank_account_name,notes,id_default_expense_account)`
	const values = `@code,@name,nullif(@contactPerson,''),nullif(@email,''),nullif(@phone,''),nullif(@paymentTermDays,'')::int,nullif(@address,''),
 nullif(@npwp,''),nullif(@nitku,''),nullif(@bankName,''),nullif(@bankAccountNumber,''),nullif(@bankAccountName,''),nullif(@notes,''),nullif(@defaultExpenseAccount,'')::uuid`
	const valid = `(@defaultExpenseAccount='' OR EXISTS(SELECT FROM chart_of_accounts WHERE id::text=@defaultExpenseAccount AND active AND NOT is_header AND account_type='EXPENSE' AND deleted_at IS NULL))`
	sql := "INSERT INTO vendors " + columns + " SELECT " + values + " WHERE " + valid
	if original != "" {
		args["original"] = original
		sql = "UPDATE vendors SET " + columns + "=(" + values + "),updated_at=now() WHERE code=@original AND " + valid
	}
	tag, err := s.db.Exec(r.Context(), sql, args)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return invalid
	}
	return nil
}
