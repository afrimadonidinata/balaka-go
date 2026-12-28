package web

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func previousPeriod(start, end string) string {
	shift := func(raw string) string {
		d, _ := time.Parse(time.DateOnly, raw)
		if d.Month() == time.February && d.Day() == 29 {
			d = d.AddDate(0, 0, -1)
		}
		return d.AddDate(-1, 0, 0).Format(time.DateOnly)
	}
	return "?startDate=" + start + "&endDate=" + end + "&compareStart=" + shift(start) + "&compareEnd=" + shift(end)
}

func comparative(kind string) bool {
	switch kind {
	case "cash-flow", "changes-in-equity", "balance-sheet", "income-statement", "period":
		return true
	}
	return false
}

func reportAmount(v decimal.Decimal) string {
	if v.IsNegative() {
		return "(" + reportAmount(v.Neg()) + ")"
	}
	whole := v.Truncate(0)
	if v.Equal(whole) {
		return rupiah(whole)
	}
	return rupiah(whole) + "," + v.Sub(whole).StringFixed(2)[2:]
}

// Match by stable row identity, including accounts present in only one period.
func (r *statement) compare(other statement) {
	r.CompareStart, r.CompareEnd = other.Start, other.End
	r.Query += "&compareStart=" + other.Start + "&compareEnd=" + other.End
	r.API["comparison"] = other.API
	key := func(row reportRow) string {
		if row.Key != "" {
			return row.Key
		}
		return row.Label
	}
	previous := map[string]string{}
	for _, row := range other.Rows {
		previous[key(row)] = row.First
	}
	for i, row := range r.Rows {
		if row.Key == "net-income" {
			r.Rows[i].Label = "Laba/rugi bersih"
		}
		value, found := previous[key(row)]
		if !found {
			value = "0"
		}
		r.Rows[i].Second = value
		delete(previous, key(row))
	}
	for _, row := range other.Rows {
		if _, ok := previous[key(row)]; ok {
			row.Second, row.First = row.First, "0"
			r.Rows = append(r.Rows, row)
		}
	}
	seen := make(map[reportSource]bool)
	for _, src := range r.Sources {
		seen[src] = true
	}
	for _, src := range other.Sources {
		if !seen[src] {
			r.Sources = append(r.Sources, src)
		}
	}
	r.Warnings = append(r.Warnings, other.Warnings...)
}

func (s *Server) statement(ctx context.Context, kind, start, end string) (statement, error) {
	return s.periodComparison(ctx, kind, start, end, "", "", false)
}
func (s *Server) periodComparison(ctx context.Context, kind, start, end, from, to string, detail bool) (statement, error) {
	var result statement
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readStatement(ctx, tx, kind, start, end, detail)
		if err != nil || from == "" {
			return err
		}
		prior, err := readStatement(ctx, tx, kind, from, to, detail)
		if err == nil {
			result.compare(prior)
		}
		return err
	})
	return result, err
}

// Net cash legs within a transaction before classifying external movements.
// A manual journal's default OPERATING template does not establish its purpose.
const movementSQL = `WITH movements AS (
 SELECT t.id,t.transaction_date,t.transaction_number,t.description,t.closing_entry,
 sum(j.debit_amount) volume,t.reference_number,t.source_document_type,tpl.template_name,tpl.cash_flow_category,
 coalesce(sum(j.debit_amount-j.credit_amount) FILTER(WHERE a.is_cash_bank),0) cash,
 coalesce(sum(j.credit_amount-j.debit_amount) FILTER(WHERE a.account_type='EQUITY'),0) capital,
 coalesce(sum(j.credit_amount-j.debit_amount) FILTER(WHERE a.account_type IN ('REVENUE','EXPENSE')),0) profit,
 bool_or(a.is_cash_bank AND j.debit_amount>0) AND bool_or(a.is_cash_bank AND j.credit_amount>0) mixed_cash,
 array_agg(DISTINCT CASE
 WHEN a.account_type='EQUITY' THEN 'financing'
 WHEN a.account_type='ASSET' AND a.account_code LIKE '1.2.%' THEN 'investing'
 WHEN a.account_type IN ('REVENUE','EXPENSE') THEN 'operating'
 ELSE 'unclassified' END) FILTER(WHERE NOT a.is_cash_bank) classes
 ` + postedSQL + ` AND t.transaction_date BETWEEN $1::text::date AND $2::text::date
 GROUP BY t.id,tpl.id)
 SELECT id::text,transaction_date::text,coalesce(transaction_number,id::text),description,
 lower(cash_flow_category),volume,cash,capital,profit,closing_entry,coalesce(reference_number LIKE 'PPA-%',false),
 CASE WHEN mixed_cash OR closing_entry THEN 'unclassified'
 WHEN source_document_type IN ('SETTLEMENT','SETTLEMENT_REVERSAL') THEN 'operating'
 WHEN template_name<>'Jurnal Manual' THEN lower(cash_flow_category)
 WHEN cardinality(classes)=1 THEN classes[1] ELSE 'unclassified' END
 FROM movements ORDER BY transaction_date,transaction_number,id`

type reportSource struct {
	ID, Date, Number, Category string
	Amount                     json.Number
}

var cashGroups = []struct{ key, label string }{
	{"operating", "Operasi"}, {"investing", "Investasi"}, {"financing", "Pendanaan"}, {"unclassified", "Belum terklasifikasi"},
}

func (r *statement) movements(ctx context.Context, tx pgx.Tx, sums map[string]decimal.Decimal, detail bool) error {
	rows, err := tx.Query(ctx, movementSQL, r.Start, r.End)
	if err != nil {
		return err
	}
	defer rows.Close()
	add := func(key string, v decimal.Decimal) { sums[key] = sums[key].Add(v) }
	r.CashItems = map[string][]obj{}
	templateTotals := map[string]decimal.Decimal{}
	for rows.Next() {
		var src reportSource
		var desc, group, templateGroup string
		var volume, cash, equity, profit decimal.Decimal
		var closing, prior bool
		if err := rows.Scan(&src.ID, &src.Date, &src.Number, &desc, &templateGroup, &volume, &cash, &equity, &profit, &closing, &prior, &group); err != nil {
			return err
		}
		templateTotals[templateGroup] = templateTotals[templateGroup].Add(cash)
		if !cash.IsZero() {
			key := "Receipts"
			if cash.IsNegative() {
				key = "Payments"
			}
			add(group+key, cash.Abs())
			if r.Kind == "cash-flow" && !detail {
				r.CashItems[group] = append(r.CashItems[group], obj{"description": desc, "amount": number(cash)})
			}
			if r.Kind == "cash-flow" && detail {
				src.Amount = number(cash)
				src.Category = group
				r.Sources = append(r.Sources, src)
			}
		}
		if !closing && !equity.IsZero() {
			key := "otherEquity"
			switch {
			case prior:
				key = "priorAdjustments"
			case cash.Equal(equity) && equity.IsPositive():
				key = "contributions"
			case cash.Equal(equity) && equity.IsNegative():
				key = "distributions"
			}
			add(key, equity)
			if r.Kind == "changes-in-equity" && detail {
				src.Amount = number(equity)
				src.Category = key
				r.Sources = append(r.Sources, src)
			}
		}
		if detail && r.Kind != "cash-flow" {
			switch {
			case r.Kind == "balance-sheet" || r.Kind == "period":
				src.Category = "journal"
				src.Amount = number(volume)
			case r.Kind == "changes-in-equity" && closing:
				src.Category = "closing"
				src.Amount = number(volume)
			case !closing && !profit.IsZero():
				src.Category = "netIncome"
				src.Amount = number(profit)
			default:
				continue
			}
			r.Sources = append(r.Sources, src)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	legacy := obj{}
	for _, g := range cashGroups[:3] {
		legacy[g.key] = number(templateTotals[g.key])
	}
	r.API["templateCashFlow"] = legacy
	for _, g := range cashGroups {
		for _, suffix := range []string{"Receipts", "Payments"} {
			add(g.key+suffix, decimal.Zero)
		}
		sums[g.key] = sums[g.key+"Receipts"].Sub(sums[g.key+"Payments"])
		add("netCashFlow", sums[g.key])
	}
	sums["cashDifference"] = sums["endingCashBalance"].Sub(sums["beginningCashBalance"]).Sub(sums["operating"]).Sub(sums["investing"]).Sub(sums["financing"])
	for _, k := range []string{"openingEquity", "contributions", "distributions", "priorAdjustments", "otherEquity", "netIncome"} {
		add(k, decimal.Zero)
		add("expectedEquity", sums[k])
	}
	sums["equityDifference"] = sums["totalEquity"].Sub(sums["expectedEquity"])
	if r.Kind == "cash-flow" && (!sums["cashDifference"].IsZero() || !sums["unclassifiedReceipts"].IsZero() || !sums["unclassifiedPayments"].IsZero()) {
		r.Warnings = append(r.Warnings, r.Start+" – "+r.End+" · Periksa mutasi belum terklasifikasi, kategori templat dan penanda kas/bank.")
	}
	if r.Kind == "changes-in-equity" && !sums["equityDifference"].IsZero() {
		r.Warnings = append(r.Warnings, r.Start+" – "+r.End+" · Periksa jurnal penutup dan mutasi ekuitas.")
	}
	if detail {
		r.API["sources"] = r.Sources
	}
	r.API["warnings"] = r.Warnings
	return nil
}

func (s reportSource) Label() string {
	return map[string]string{"operating": "Operasi", "investing": "Investasi", "financing": "Pendanaan", "unclassified": "Belum terklasifikasi", "contributions": "Setoran", "distributions": "Distribusi", "netIncome": "Laba/rugi", "priorAdjustments": "Koreksi periode lalu", "otherEquity": "Ekuitas lain", "journal": "Total debit", "closing": "Penutup · total debit"}[s.Category]
}
