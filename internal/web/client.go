package web

import (
	"context"
	_ "embed"
	"net/http"
	"regexp"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

//go:embed clients.js
var clientJS string

var clientFields = []partyField{
	{"code", "Kode", "text", 50}, {"name", "Nama", "text", 255}, {"contactPerson", "Kontak", "text", 255},
	{"email", "Email", "email", 255}, {"phone", "Telepon", "tel", 50}, {"address", "Alamat", "textarea", 0}, {"notes", "Catatan", "textarea", 0},
	{"idType", "Tipe Identitas", "identity", 10}, {"npwp", "NPWP", "text", 20}, {"nitku", "NITKU", "text", 22}, {"nik", "NIK", "text", 16},
}
var clientNPWP = regexp.MustCompile(`^([0-9]{2}\.[0-9]{3}\.[0-9]{3}\.[0-9]-[0-9]{3}\.[0-9]{3}|[0-9]{16})$`)

const clientByCode = `SELECT id,code,name,contact_person "contactPerson",email,phone,address,notes,coalesce(id_type,'TIN') "idType",npwp,nitku,nik,active FROM clients WHERE code=$1`

func validateClient(v obj, problems map[string]string) {
	if v["idType"] == "" {
		v["idType"] = "TIN"
	}
	if v["idType"] != "TIN" && v["idType"] != "NIK" {
		problems["idType"] = "Tipe identitas tidak valid"
	}
	if n := v["npwp"].(string); n != "" && !clientNPWP.MatchString(n) {
		problems["npwp"] = "Format NPWP tidak valid (XX.XXX.XXX.X-XXX.XXX atau 16 digit)"
	}
}

func (s *Server) saveClient(r *http.Request, original string, v obj) error {
	const columns = `(code,name,contact_person,email,phone,address,notes,id_type,npwp,nitku,nik)`
	const values = `(@code,@name,nullif(@contactPerson,''),nullif(@email,''),nullif(@phone,''),nullif(@address,''),nullif(@notes,''),@idType,nullif(@npwp,''),nullif(@nitku,''),nullif(@nik,''))`
	query := "INSERT INTO clients " + columns + " VALUES " + values
	args := pgx.NamedArgs(v)
	if original != "" {
		args["original"] = original
		query = "UPDATE clients SET " + columns + "=" + values + ",updated_at=now() WHERE code=@original"
	}
	tag, err := s.db.Exec(r.Context(), query, args)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (s *Server) clientHistory(ctx context.Context, d, v obj, roles []string) error {
	if security.Can(roles, "PROJECT_VIEW") {
		rows, err := list(ctx, s.db, "SELECT code,name FROM projects WHERE id_client=$1 ORDER BY name,code", v["id"])
		if err != nil {
			return err
		}
		d["ShowProjects"], d["Projects"] = true, rows
	}
	if security.Can(roles, "INVOICE_VIEW") {
		rows, err := list(ctx, s.db, `SELECT invoice_number num,invoice_date issued,due_date due,(amount+tax_amount)::text total,status FROM invoices WHERE id_client=$1 ORDER BY invoice_date DESC,invoice_number`, v["id"])
		if err != nil {
			return err
		}
		for _, row := range rows {
			row["Total"] = strings.TrimPrefix(calcMoney(dec(row["total"].(string))), "Rp ")
			row["Status"] = invoiceStatuses[row["status"].(string)]
		}
		d["ShowInvoices"], d["Invoices"] = true, rows
	}
	if npwp, _ := v["npwp"].(string); npwp != "" && security.Can(roles, "TAX_REPORT_VIEW") {
		rows, err := list(ctx, s.db, `SELECT count(*) n,coalesce(sum(dpp),0)::text dpp,coalesce(sum(ppn),0)::text ppn,coalesce(sum(tax_amount),0)::text pph FROM tax_transaction_details WHERE counterparty_npwp=$1`, npwp)
		if err != nil {
			return err
		}
		for _, key := range []string{"dpp", "ppn", "pph"} {
			rows[0][key] = calcMoney(dec(rows[0][key].(string)))
		}
		d["Tax"] = rows[0]
	}
	return nil
}
