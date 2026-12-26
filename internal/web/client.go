package web

import (
	"context"
	_ "embed"
	"regexp"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

//go:embed clients.js
var clientJS string

var clientGroups = []partyGroup{
	{"Identitas", []partyField{
		{"code", "Kode", "text", 50}, {"name", "Nama", "text", 255}}},
	{"Kontak", []partyField{{"contactPerson", "Kontak", "text", 255},
		{"email", "Email", "email", 255}, {"phone", "Telepon", "tel", 50}}},
	{"Alamat dan catatan", []partyField{{"address", "Alamat", "textarea", 0}, {"notes", "Catatan", "textarea", 0}}},
	{"Pajak", []partyField{{"idType", "Tipe Identitas", "identity", 10}, {"npwp", "NPWP", "text", 20}, {"nitku", "NITKU", "text", 22}, {"nik", "NIK", "text", 16}}},
}
var clientNPWP = regexp.MustCompile(`^([0-9]{2}\.[0-9]{3}\.[0-9]{3}\.[0-9]-[0-9]{3}\.[0-9]{3}|[0-9]{16})$`)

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

func projectStatusLabel(status string) string {
	switch status {
	case "ACTIVE":
		return "Aktif"
	case "COMPLETED":
		return "Selesai"
	case "ARCHIVED":
		return "Diarsipkan"
	default:
		return status
	}
}

func (s *Server) clientHistory(ctx context.Context, d, v obj, roles []string) error {
	if security.Can(roles, "PROJECT_VIEW") {
		rows, err := filteredProjects(ctx, s.db, projectFilter{client: v["id"].(string)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			row["Status"] = projectStatusLabel(row["status"].(string))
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
