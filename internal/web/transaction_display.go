package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func resolveMappings(ctx context.Context, tx pgx.Tx, in *posting, mappings map[string]string) error {
	if mappings == nil {
		return nil
	}
	if in.AccountSlots == nil {
		in.AccountSlots = map[string]string{}
	}
	for line, account := range mappings {
		var hint string
		if err := tx.QueryRow(ctx, "SELECT account_hint FROM journal_template_lines WHERE id=$1 AND id_journal_template=$2 AND deleted_at IS NULL AND id_account IS NULL", line, in.TemplateID).Scan(&hint); err != nil {
			return invalid
		}
		in.AccountSlots[hint] = account
	}
	return nil
}

func postingConflict(ctx context.Context, tx pgx.Tx, id string) error {
	var year, month int
	err := tx.QueryRow(ctx, `SELECT f.year,f.month FROM transactions t JOIN fiscal_periods f
 ON f.year=extract(year FROM t.transaction_date) AND f.month=extract(month FROM t.transaction_date)
 WHERE t.id=$1 AND t.status='DRAFT' AND f.status='MONTH_CLOSED'`, id).Scan(&year, &month)
	if err != nil {
		return conflict
	}
	months := [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	return correctionConflict(fmt.Sprintf("Cannot post journal entry. Fiscal period %s %d is Tutup Bulan", months[month], year))
}

func displayAmount(value string) string {
	v := dec(value)
	result := rupiah(v.Truncate(0))
	if !v.IsInteger() {
		result += "," + strings.Split(v.StringFixed(2), ".")[1]
	}
	return result
}

func (s *Server) transactionDisplay(r *http.Request, id string, row obj) (obj, error) {
	ctx := r.Context()
	d := obj{"Debit": displayAmount(row["debit"].(string)), "Credit": displayAmount(row["credit"].(string))}
	if row["status"] != "DRAFT" {
		lines, err := list(ctx, s.db, `SELECT a.account_code "accountCode",j.debit_amount::text "debitAmount",j.credit_amount::text "creditAmount",j.is_reversal reversal FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE j.id_transaction=$1 AND j.deleted_at IS NULL ORDER BY j.line_order`, id)
		for _, line := range lines {
			for _, key := range []string{"debitAmount", "creditAmount"} {
				line[key] = displayAmount(line[key].(string))
			}
		}
		d["Lines"] = lines
		return d, err
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		preview, e := journalPreview(ctx, tx, id)
		if e != nil {
			return e
		}
		lines := preview["entries"].([]obj)
		for _, line := range lines {
			for _, key := range []string{"debitAmount", "creditAmount"} {
				line[key] = displayAmount(fmt.Sprint(line[key]))
			}
		}
		d["Lines"] = lines
		d["Debit"] = displayAmount(preview["totalDebit"].(json.Number).String())
		d["Credit"] = displayAmount(preview["totalCredit"].(json.Number).String())
		return nil
	})
	if err != nil {
		// Drafts can be saved before every variable or account has been supplied.
		if _, ok := err.(*correctionError); ok || err == invalid {
			return d, nil
		}
	}
	return d, err
}
