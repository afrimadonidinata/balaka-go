package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type reportRow struct{ Label, First, Second, Key string }
type statement struct {
	format                                                   numberFormat
	Title, Kind, Start, End, Query, CompareStart, CompareEnd string
	Sources                                                  []reportSource
	CashItems                                                map[string][]obj
	Warnings                                                 []string
	Rows                                                     []reportRow
	API                                                      obj
}

func number(v decimal.Decimal) json.Number { return json.Number(v.StringFixed(2)) }
func groupThousands(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

func rupiah(v decimal.Decimal) string {
	s := groupThousands(v.Abs().StringFixed(0))
	if v.IsNegative() {
		return "(" + s + ")"
	}
	return s
}

var titles = map[string]string{"changes-in-equity": "Perubahan Ekuitas", "period": "Laporan Periode", "income-statement": "Laporan Laba Rugi", "balance-sheet": "Neraca", "cash-flow": "Arus Kas", "trial-balance": "Neraca Saldo", "ppn-summary": "Ringkasan PPN", "pph23-withholding": "Pemotongan PPh 23"}

const postedSQL = ` FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN chart_of_accounts a ON a.id=j.id_account JOIN journal_templates tpl ON tpl.id=t.id_journal_template WHERE t.status='POSTED' AND t.deleted_at IS NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL AND j.posted_at IS NOT NULL `

func readStatement(ctx context.Context, tx pgx.Tx, kind, start, end string, detail bool) (statement, error) {
	rpt := statement{format: numbers(ctx), Title: titles[kind], Kind: kind, Start: start, End: end, Query: "?startDate=" + start + "&endDate=" + end}
	rows, err := tx.Query(ctx, `SELECT account_code,account_name,account_type,normal_balance,a.is_cash_bank,
 sum(debit_amount-credit_amount)::text,
 coalesce(sum(debit_amount) FILTER(WHERE transaction_date>=$1::text::date AND NOT closing_entry),0)::text,
 coalesce(sum(credit_amount) FILTER(WHERE transaction_date>=$1::text::date AND NOT closing_entry),0)::text,
 coalesce(sum(debit_amount-credit_amount) FILTER(WHERE transaction_date<$1::text::date),0)::text`+postedSQL+` AND transaction_date<=$2::text::date GROUP BY a.id ORDER BY account_code`, start, end)
	if err != nil {
		return rpt, err
	}
	defer rows.Close()
	api := obj{"startDate": start, "endDate": end, "asOfDate": end}
	rpt.API = api
	sums := map[string]decimal.Decimal{}
	items, rev, exp := []obj{}, []obj{}, []obj{}
	var components []reportRow
	var componentAPI []obj
	for _, k := range strings.Fields("beginningCashBalance endingCashBalance openingAssets openingLiabilities openingEquity openingEarnings") {
		sums[k] = decimal.Zero
	}
	add := func(key string, v decimal.Decimal) { sums[key] = sums[key].Add(v) }
	for rows.Next() {
		var code, name, typ, normal string
		var cash bool
		var values [4]string
		if e := rows.Scan(&code, &name, &typ, &normal, &cash, &values[0], &values[1], &values[2], &values[3]); e != nil {
			return rpt, e
		}
		var x [4]decimal.Decimal
		for i, val := range values {
			x[i], err = decimal.NewFromString(val)
			if err != nil {
				return rpt, err
			}
		}
		balance, movement := x[0], x[2].Sub(x[1])
		label := code + " · " + name
		if cash {
			add("beginningCashBalance", x[3])
			add("endingCashBalance", balance)
		}
		if kind == "cash-flow" && cash {

			rpt.Rows = append(rpt.Rows, reportRow{label, rpt.format.amount(balance), "", ""})
		}
		account := obj{"accountCode": code, "accountName": name, "normalBalance": normal, "accountType": typ}
		debit, credit := decimal.Max(balance, decimal.Zero), decimal.Max(balance.Neg(), decimal.Zero)
		if !balance.IsZero() {
			items = append(items, obj{"account": account, "debitBalance": number(debit), "creditBalance": number(credit)})
			if kind == "trial-balance" {
				rpt.Rows = append(rpt.Rows, reportRow{label, rpt.format.amount(debit), rpt.format.amount(credit), ""})
			}
		}
		add("totalDebit", debit)
		add("totalCredit", credit)
		switch typ {
		case "ASSET":
			add("totalAssets", balance)
			add("openingAssets", x[3])
		case "LIABILITY":
			add("totalLiabilities", balance.Neg())
			add("openingLiabilities", x[3].Neg())
		case "EQUITY":
			add("openingEquity", x[3].Neg())
			if kind == "changes-in-equity" {
				components = append(components, reportRow{"Awal · " + label, rpt.format.amount(x[3].Neg()), "", ""}, reportRow{"Akhir · " + label, rpt.format.amount(balance.Neg()), "", ""})
				componentAPI = append(componentAPI, obj{"account": account, "opening": number(x[3].Neg()), "closing": number(balance.Neg()), "movement": number(movement), "closingTransfer": number(x[3].Sub(balance).Sub(movement))})
			}
			add("totalEquity", balance.Neg())
		case "REVENUE", "EXPENSE":
			add("openingEarnings", x[3].Neg())
			add("openingEquity", x[3].Neg())
			add("currentYearEarnings", balance.Neg())
			add("totalEquity", balance.Neg())
			if !movement.IsZero() {
				if typ == "REVENUE" {
					add("totalRevenue", movement)
					rev = append(rev, obj{"account": account, "balance": number(movement)})
				} else {
					add("totalExpense", movement.Neg())
					exp = append(exp, obj{"account": account, "balance": number(movement.Neg())})
				}
				if kind == "income-statement" || kind == "period" {
					rpt.Rows = append(rpt.Rows, reportRow{label, rpt.format.amount(movement), "", strings.ToLower(typ) + "-" + code})
				}
			}
		}
		if kind == "balance-sheet" && typ != "REVENUE" && typ != "EXPENSE" && !balance.IsZero() {
			if typ != "ASSET" {
				balance = balance.Neg()
			}
			rpt.Rows = append(rpt.Rows, reportRow{label, rpt.format.amount(balance), "", ""})
		}
		switch code {
		case "1.1.25":
			add("ppnMasukan", movement.Neg())
		case "2.1.03":
			add("ppnKeluaran", movement)
		case "2.1.21":
			add("totalWithheld", x[2])
			add("totalDeposited", x[1])
		}
	}
	if err = rows.Err(); err != nil {
		return rpt, err
	}
	api["items"] = items
	api["revenueItems"] = rev
	api["expenseItems"] = exp
	for _, k := range strings.Fields("totalAssets totalEquity totalLiabilities totalExpense totalRevenue currentYearEarnings totalDebit totalCredit ppnMasukan ppnKeluaran totalWithheld totalDeposited") {
		add(k, decimal.Zero)
	}
	sums["netIncome"] = sums["totalRevenue"].Sub(sums["totalExpense"])
	sums["totalLiabilitiesEquity"] = sums["totalLiabilities"].Add(sums["totalEquity"])
	sums["netPPN"] = sums["ppnKeluaran"].Sub(sums["ppnMasukan"])
	sums["balance"] = sums["totalWithheld"].Sub(sums["totalDeposited"])
	if comparative(kind) {
		if err := rpt.movements(ctx, tx, sums, detail); err != nil {
			return rpt, err
		}
	} else {
		// Keep the legacy template split without loading transaction details for tax and trial reports.
		rows, err := tx.Query(ctx, `SELECT lower(tpl.cash_flow_category),sum(j.debit_amount-j.credit_amount)`+postedSQL+`
 AND a.is_cash_bank AND t.transaction_date BETWEEN $1::text::date AND $2::text::date GROUP BY tpl.cash_flow_category`, start, end)
		if err != nil {
			return rpt, err
		}
		defer rows.Close()
		for _, key := range []string{"operating", "financing", "investing", "netCashFlow"} {
			add(key, decimal.Zero)
		}
		for rows.Next() {
			var key string
			var amount decimal.Decimal
			if err := rows.Scan(&key, &amount); err != nil {
				return rpt, err
			}
			add(key, amount)
			add("netCashFlow", amount)
		}
		if err := rows.Err(); err != nil {
			return rpt, err
		}
	}
	for k, v := range sums {
		api[k] = number(v)
	}
	total := func(key, label, field string) {
		value := sums[field]
		if field == "totalExpense" || field == "ppnMasukan" || field == "totalDeposited" {
			value = value.Neg()
		}
		rpt.Rows = append(rpt.Rows, reportRow{label, rpt.format.amount(value), "", key})
	}
	switch kind {
	case "trial-balance":
		rpt.Rows = append(rpt.Rows, reportRow{"Total", rpt.format.amount(sums["totalDebit"]), rpt.format.amount(sums["totalCredit"]), "trial"})
	case "income-statement", "period":
		total("total-revenue", "Total Pendapatan", "totalRevenue")
		total("total-expense", "Total Beban", "totalExpense")
		label := "LABA BERSIH"
		if sums["netIncome"].IsNegative() {
			label = "RUGI BERSIH"
		}
		total("net-income", label, "netIncome")
	case "cash-flow":
		total("opening-balance", "Saldo awal kas", "beginningCashBalance")
		for _, g := range cashGroups {
			total(g.key+"-receipts", g.label+" · Penerimaan", g.key+"Receipts")
			total(g.key+"-payments", g.label+" · Pengeluaran", g.key+"Payments")
			total(g.key, g.label, g.key)
		}
		total("net-cash", "Perubahan kas", "netCashFlow")
		total("ending-balance", "Saldo akhir kas", "endingCashBalance")
		total("cash-difference", "Selisih terhadap tiga kategori", "cashDifference")
	case "changes-in-equity":
		api["components"] = componentAPI
		rpt.Rows = append(rpt.Rows, components...)
		total("opening-earnings", "Awal · Laba/rugi belum ditutup", "openingEarnings")
		total("closing-earnings", "Akhir · Laba/rugi belum ditutup", "currentYearEarnings")
		total("opening-equity", "Ekuitas awal", "openingEquity")
		total("contributions", "Setoran modal tunai", "contributions")
		total("distributions", "Distribusi tunai", "distributions")
		total("net-income", "Laba/rugi periode", "netIncome")
		total("prior-adjustments", "Koreksi periode lalu", "priorAdjustments")
		total("other-equity", "Mutasi ekuitas lain", "otherEquity")
		total("total-equity", "Ekuitas akhir", "totalEquity")
		total("equity-difference", "Selisih rekonsiliasi", "equityDifference")
	case "ppn-summary":
		total("ppn-keluaran", "PPN Keluaran", "ppnKeluaran")
		total("ppn-masukan", "PPN Masukan", "ppnMasukan")
		total("net-ppn", "PPN Neto", "netPPN")
	case "pph23-withholding":
		total("total-withheld", "Dipotong", "totalWithheld")
		total("total-deposited", "Disetor", "totalDeposited")
		total("balance", "Saldo", "balance")
	}
	if kind == "balance-sheet" || kind == "period" {
		total("opening-assets", "Aset awal", "openingAssets")
		total("opening-liabilities", "Liabilitas awal", "openingLiabilities")
		total("opening-equity", "Ekuitas awal", "openingEquity")
		total("total-assets", "Total Aset", "totalAssets")
		total("total-liabilities", "Total Liabilitas", "totalLiabilities")
		total("total-equity", "Total Ekuitas", "totalEquity")
		total("total-liabilities-equity", "Total Liabilitas dan Ekuitas", "totalLiabilitiesEquity")
	}
	return rpt, nil
}

func (s *Server) reports(w http.ResponseWriter, r *http.Request, roles []string) {
	if !security.Can(roles, "REPORT_VIEW") {
		s.fail(w, 403)
		return
	}
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/reports"), "/")
	api := strings.HasPrefix(path, "api/")
	kind, mode, _ := strings.Cut(strings.TrimPrefix(path, "api/"), "/")
	if kind == "" {
		kind = "period"
	}
	tagReport := path == "tag-summary"
	canViewTags := security.Can(roles, "TAG_VIEW")
	if tagReport && !canViewTags {
		s.fail(w, 403)
		return
	}
	if r.Method != "GET" || (!tagReport && titles[kind] == "") {
		s.fail(w, 404)
		return
	}
	q := r.URL.Query()
	start, end := q.Get("startDate"), q.Get("endDate")
	if q.Get("asOfDate") != "" {
		end = q.Get("asOfDate")
	}
	if end == "" {
		end = time.Now().Format(time.DateOnly)
	}
	if d, e := time.Parse(time.DateOnly, end); e != nil || d.Year() == 0 {
		s.fail(w, 400)
		return
	}
	if start == "" {
		start = end[:4] + "-01-01"
		if tagReport {
			start = time.Now().Format("2006-01") + "-01"
		}
	}
	if d, e := time.Parse(time.DateOnly, start); e != nil || d.Year() == 0 || start > end {
		s.fail(w, 400)
		return
	}
	if tagReport {
		s.tagSummary(w, r, start, end)
		return
	}
	from, to := q.Get("compareStart"), q.Get("compareEnd")
	if from != "" || to != "" {
		first, a := time.Parse(time.DateOnly, from)
		_, b := time.Parse(time.DateOnly, to)
		if !comparative(kind) || a != nil || b != nil || from > to || first.Year() == 0 {
			s.fail(w, 400)
			return
		}
	}
	rpt, e := s.periodComparison(r.Context(), kind, start, end, from, to, security.Can(roles, "TRANSACTION_VIEW"))
	if e != nil {
		s.fail(w, 500)
		return
	}
	if api {
		respond(w, 200, rpt.API)
		return
	}
	if mode == "export/excel" || mode == "export/pdf" {
		if !security.Can(roles, "REPORT_EXPORT") {
			s.fail(w, 403)
			return
		}
		exportReport(w, rpt, mode)
		return
	}
	if mode != "" && mode != "print" {
		s.fail(w, 404)
		return
	}
	years, e := list(r.Context(), s.db, "SELECT DISTINCT year FROM fiscal_periods ORDER BY year DESC")
	if e != nil {
		s.fail(w, 500)
		return
	}
	presets := []obj{}
	for _, year := range years {
		y := fmt.Sprint(year["year"])
		presets = append(presets, obj{"Year": y, "Spans": []string{"01-01&endDate=" + y + "-12-31", "01-01&endDate=" + y + "-03-31", "04-01&endDate=" + y + "-06-30", "07-01&endDate=" + y + "-09-30", "10-01&endDate=" + y + "-12-31"}})
	}
	s.accountPage(w, r, "reports", obj{"CanExport": security.Can(roles, "REPORT_EXPORT"), "CanSelfTest": security.Can(roles, "TAX_REPORT_VIEW"), "CanViewTags": canViewTags, "Report": rpt, "Comparative": comparative(kind), "PreviousYear": previousPeriod(start, end), "BaseQuery": "?startDate=" + start + "&endDate=" + end, "Presets": presets, "Print": mode == "print"}, 200)
}
