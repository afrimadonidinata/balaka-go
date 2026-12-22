package web

import "net/http"

type tagSection struct {
	Name  string
	Rows  []obj
	Total obj
}

func (s *Server) tagSummary(w http.ResponseWriter, r *http.Request, start, end string) {
	rows, err := list(r.Context(), s.db, `WITH tagged AS (
 SELECT g.name category,a.name label,t.id,
 CASE WHEN j.category IN ('INCOME','RECEIPT') THEN t.amount ELSE 0 END income,
 CASE WHEN j.category IN ('INCOME','RECEIPT') THEN 0 ELSE t.amount END expense
 FROM transactions t JOIN transaction_tags b ON b.id_transaction=t.id
 JOIN tags a ON a.id=b.id_tag JOIN tag_types g ON g.id=a.id_tag_type
 JOIN journal_templates j ON j.id=t.id_journal_template
 WHERE t.status='POSTED' AND t.transaction_date BETWEEN $1 AND $2
 AND t.deleted_at IS NULL AND a.deleted_at IS NULL AND g.deleted_at IS NULL), per_label AS (
 SELECT category,label,count(DISTINCT id) qty,sum(income) income,sum(expense) expense
 FROM tagged GROUP BY category,label)
 SELECT category,label,sum(qty) qty,sum(income)::text income,sum(expense)::text expense,
 sum(income-expense)::text net FROM per_label
 GROUP BY ROLLUP(category,label) HAVING grouping(category)=0
 ORDER BY category,label NULLS LAST`, start, end)
	if err != nil {
		s.fail(w, 500)
		return
	}
	var groups []tagSection
	var section tagSection
	for _, row := range rows {
		for _, key := range []string{"income", "expense", "net"} {
			amount := dec(row[key].(string))
			value := rupiah(amount.Abs())
			if amount.IsNegative() {
				value = "-" + value
			}
			row[key] = value
		}
		// ROLLUP emits the subtotal after the labels in each group.
		if row["label"] == nil {
			section.Name = row["category"].(string)
			section.Total = row
			groups = append(groups, section)
			section = tagSection{}
		} else {
			section.Rows = append(section.Rows, row)
		}
	}
	s.accountPage(w, r, "reports", obj{"TagSummary": true, "Start": start, "End": end, "Groups": groups}, 200)
}
