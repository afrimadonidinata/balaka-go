package web

import (
	"github.com/shopspring/decimal"
	"net/http"
)

func (s *Server) quickChoices(r *http.Request, data obj) error {
	ctx := r.Context()
	const active = ` FROM journal_templates WHERE is_current_version AND active AND deleted_at IS NULL `
	frequent, err := list(ctx, s.db, `SELECT id,template_name name,usage_count::text uses`+active+`AND usage_count>0 ORDER BY usage_count DESC,template_name,id LIMIT 6`)
	if err != nil {
		return err
	}
	recent, err := list(ctx, s.db, `SELECT id,template_name name, to_char(last_used_at,'FMDD')||' '||
 (ARRAY['Jan','Feb','Mar','Apr','Mei','Jun','Jul','Agu','Sep','Okt','Nov','Des'])[extract(month from last_used_at)::int]||to_char(last_used_at,' HH24:MI') used`+active+`AND last_used_at IS NOT NULL ORDER BY last_used_at DESC,template_name,id LIMIT 5`)
	if err != nil {
		return err
	}
	data["Frequent"], data["Latest"] = frequent, recent
	if len(frequent)+len(recent) == 0 {
		data["Available"], err = list(ctx, s.db, `SELECT id,template_name name`+active+`ORDER BY template_name,id LIMIT 12`)
	}
	return err
}

func previewTotals(n numberFormat, data obj, lines []obj, amount string) {
	debit, credit := decimal.Zero, decimal.Zero
	complete := len(lines) > 0
	for _, line := range lines {
		value := previewFormula(line["formula"].(string), amount)
		if value == nil {
			complete = false
			continue
		}
		line["value"] = *value
		line["display"] = n.Number(*value)
		if line["position"] == "DEBIT" {
			debit = debit.Add(dec(*value))
		} else {
			credit = credit.Add(dec(*value))
		}
	}
	if complete {
		data["Debit"], data["Credit"] = n.Number(debit.String()), n.Number(credit.String())
	}
}
