package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const reportUUID = "[a-fA-F0-9]{8}-(?:[a-fA-F0-9]{4}-){3}[a-fA-F0-9]{12}"

var analysisID = regexp.MustCompile("^/api/analysis/transactions/" + reportUUID + "$")
var ledgerID = regexp.MustCompile("^/api/analysis/accounts/" + reportUUID + "/ledger$")

func init() {
	for _, report := range strings.Fields("company snapshot accounts drafts receivables payables income-statement balance-sheet trial-balance cash-flow tax-summary transactions/{id} accounts/{id}/ledger") {
		routes["/api/analysis/"+report] = "analysis:read"
	}
}

func (s *Server) analysis(w http.ResponseWriter, r *http.Request, user string) {
	ctx := r.Context()
	kind := strings.TrimPrefix(r.URL.Path, "/api/analysis/")
	q := r.URL.Query()
	params := obj{}
	data := obj{}
	var err error
	switch {
	case kind == "company":
		err = s.db.QueryRow(ctx, `SELECT json_build_object('companyName',company_name,'industry',industry,'currencyCode',currency_code,'fiscalYearStartMonth',fiscal_year_start_month) FROM company_config LIMIT 1`).Scan(&data)
	case kind == "accounts":
		data["accounts"], err = list(ctx, s.db, `SELECT id,account_code code,account_name name,account_type type,normal_balance "normalBalance" FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code`)
	case kind == "drafts":
		size := 20
		if q.Has("size") {
			size, err = strconv.Atoi(q.Get("size"))
		}
		if err != nil || size < 1 || size > 100 {
			problem(w, 400, "invalid_size")
			return
		}
		page := 0
		if q.Has("page") {
			page, err = strconv.Atoi(q.Get("page"))
		}
		if err != nil || page < 0 || page > 2147483647 {
			problem(w, 400, "invalid_page")
			return
		}
		filter := draftFilter{Status: "PENDING", Creator: &user}
		data["currentPage"], data["pageSize"] = page, size
		data["items"], err = filter.page(ctx, s.db, page, size)
		if err == nil {
			data["totalElements"], err = filter.count(ctx, s.db)
		}
	case analysisID.MatchString(r.URL.Path):
		id := strings.TrimPrefix(kind, "transactions/")
		kind = "transaction"
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { var e error; data, e = journalView(ctx, tx, id); return e })
	default:
		start, end := q.Get("startDate"), q.Get("endDate")
		switch kind {
		case "trial-balance", "balance-sheet", "receivables", "payables":
			end = q.Get("asOfDate")
			start = end
			params["asOfDate"] = end
		case "snapshot":
			month := q.Get("month")
			if q.Has("year") {
				n, _ := strconv.Atoi(month)
				month = fmt.Sprintf("%s-%02d", q.Get("year"), n)
			}
			d, e := time.Parse("2006-01", month)
			if e != nil {
				problem(w, 400, "invalid_month")
				return
			}
			start, end = month+"-01", d.AddDate(0, 1, -1).Format(time.DateOnly)
			params["month"] = month
		default:
			params["startDate"] = start
			params["endDate"] = end
		}
		a, e1 := time.Parse(time.DateOnly, start)
		_, e2 := time.Parse(time.DateOnly, end)
		if e1 != nil || e2 != nil || start > end || a.Year() < 1 {
			problem(w, 400, "invalid_period")
			return
		}
		if ledgerID.MatchString(r.URL.Path) {
			data, err = s.accountLedger(ctx, strings.Split(kind, "/")[1], start, end)
			kind = "account-ledger"
		} else {
			data, err = s.analysisFigures(ctx, kind, start, end)
		}
	}
	var configErr *postingConfigError
	if errors.As(err, &configErr) {
		respond(w, 500, obj{"error": "CONFIGURATION_ERROR", "message": configErr.Error()})
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "not_found")
		return
	}
	if err != nil {
		problem(w, 500, "report_unavailable")
		return
	}
	respond(w, 200, obj{"reportType": kind, "data": data, "parameters": params, "metadata": obj{"currency": "IDR"}})
}

type postingConfigError struct{ account string }

func (e *postingConfigError) Error() string {
	return "Akun " + e.account + " belum dikonfigurasi di Pengaturan Perusahaan"
}

func (s *Server) analysisFigures(ctx context.Context, kind, start, end string) (obj, error) {
	report, err := s.statement(ctx, kind, start, end)
	if err != nil {
		return nil, err
	}
	data := report.API
	for _, key := range []string{"items", "revenueItems", "expenseItems"} {
		for _, row := range data[key].([]obj) {
			for k, v := range row["account"].(obj) {
				row[k] = v
			}
			delete(row, "account")
		}
	}
	switch kind {
	case "snapshot", "receivables", "payables":
		return s.snapshotFigures(ctx, kind, start, end, data)
	case "tax-summary":
		data = obj{}
		data["items"], err = list(ctx, s.db, `WITH tax AS (SELECT j.id_account,sum(j.debit_amount) dr,sum(j.credit_amount) cr`+postedSQL+` AND t.transaction_date BETWEEN $1::text::date AND $2::text::date GROUP BY j.id_account)
 SELECT account_code "accountCode",account_name label,coalesce(dr,0) debit,coalesce(cr,0) credit,coalesce(CASE WHEN normal_balance='DEBIT' THEN dr-cr ELSE cr-dr END,0) balance FROM chart_of_accounts a LEFT JOIN tax ON tax.id_account=a.id WHERE account_code IN ('1.1.25','2.1.03','2.1.20','2.1.21','2.1.22','2.1.23','2.1.24') AND a.deleted_at IS NULL ORDER BY account_code`, start, end)
		if err == nil {
			data["filings"], err = list(ctx, s.db, `SELECT tax_type "taxType",period_year AS "year",period_month AS "month",status FROM tax_filings WHERE make_date(period_year,coalesce(period_month,12),1) BETWEEN date_trunc('month',$1::text::date) AND $2::text::date ORDER BY period_year,period_month,tax_type`, start, end)
		}
	case "cash-flow":
		for _, k := range []string{"operating", "financing", "investing"} {
			data[k+"Total"] = data[k]
			data[k+"Items"], err = list(ctx, s.db, `SELECT t.description,sum(j.debit_amount-j.credit_amount) amount`+postedSQL+` AND t.transaction_date BETWEEN $1::text::date AND $2::text::date AND a.is_cash_bank AND tpl.cash_flow_category=$3 GROUP BY t.id ORDER BY t.transaction_date,t.transaction_number`, start, end, strings.ToUpper(k))
			if err != nil {
				break
			}
		}
		if err == nil {
			var opening, closing string
			err = s.db.QueryRow(ctx, `SELECT coalesce(sum(j.debit_amount-j.credit_amount) FILTER(WHERE transaction_date<$1::text::date),0)::text,coalesce(sum(j.debit_amount-j.credit_amount),0)::text`+postedSQL+` AND a.is_cash_bank AND transaction_date<=$2::text::date`, start, end).Scan(&opening, &closing)
			data["beginningCashBalance"] = number(dec(opening))
			data["endingCashBalance"] = number(dec(closing))
			data["netCashChange"] = data["netCashFlow"]
		}
	}

	return data, err
}
func (s *Server) snapshotFigures(ctx context.Context, kind, start, end string, data obj) (obj, error) {
	var err error
	var ar, ap string
	err = s.db.QueryRow(ctx, `SELECT coalesce(a.account_code,''),coalesce(b.account_code,'') FROM company_config c LEFT JOIN chart_of_accounts a ON a.id=c.id_receivable_account LEFT JOIN chart_of_accounts b ON b.id=c.id_payable_account LIMIT 1`).Scan(&ar, &ap)
	if err != nil {
		return nil, err
	}
	if ar == "" && kind != "payables" || ap == "" && kind != "receivables" {
		account := "Hutang Usaha"
		if ar == "" && kind != "payables" {
			account = "Piutang Usaha"
		}
		return nil, &postingConfigError{account}
	}
	balances := obj{}
	for key, code := range map[string]string{"receivables": ar, "payables": ap} {
		if key != kind && kind != "snapshot" {
			continue
		}
		total := dec("0")
		items := []obj{}
		for _, row := range data["items"].([]obj) {
			c := row["accountCode"].(string)
			if c != code && !strings.HasPrefix(c, code+".") {
				continue
			}
			amount := dec(fmt.Sprint(row["debitBalance"])).Sub(dec(fmt.Sprint(row["creditBalance"])))
			if key == "payables" {
				amount = amount.Neg()
			}
			row["balance"] = number(amount)
			items = append(items, row)
			total = total.Add(amount)
		}
		if kind == "snapshot" {
			balances[key+"Balance"] = number(total)
		} else {
			balances["totalBalance"] = number(total)
			balances["items"] = items
		}
	}
	if kind == "snapshot" {
		var cash string
		var count int
		err = s.db.QueryRow(ctx, `SELECT coalesce(sum(j.debit_amount-j.credit_amount) FILTER(WHERE a.is_cash_bank),0)::text,count(DISTINCT t.id) FILTER(WHERE transaction_date>=$1::text::date AND NOT closing_entry)`+postedSQL+` AND transaction_date<=$2::text::date`, start, end).Scan(&cash, &count)
		balances["month"] = start[:7]
		balances["revenue"] = data["totalRevenue"]
		balances["expense"] = data["totalExpense"]
		balances["netProfit"] = data["netIncome"]
		balances["transactionCount"] = count
		balances["cashBalance"] = number(dec(cash))
	}
	data = balances
	return data, err
}
func (s *Server) accountLedger(ctx context.Context, id, start, end string) (obj, error) {
	return s.ledgerData(ctx, id, start, end, false)
}
func (s *Server) ledgerData(ctx context.Context, id, start, end string, details bool) (obj, error) {
	var code, name, normal, opening string
	err := s.db.QueryRow(ctx, `SELECT account_code,account_name,normal_balance,coalesce((SELECT sum(j.debit_amount-j.credit_amount)`+postedSQL+` AND a.id=$1 AND transaction_date<$2::text::date),0)::text FROM chart_of_accounts WHERE id=$1 AND deleted_at IS NULL`, id, start).Scan(&code, &name, &normal, &opening)
	if err != nil {
		return nil, err
	}
	extra := ""
	if details {
		extra = `j.id,t.id "transactionId",t.description,t.transaction_number "transactionNumber",`
	}
	items, err := list(ctx, s.db, `SELECT `+extra+`t.transaction_date "transactionDate",j.journal_number "journalNumber",j.debit_amount::text debit,j.credit_amount::text credit`+postedSQL+` AND a.id=$1 AND transaction_date BETWEEN $2::text::date AND $3::text::date ORDER BY transaction_date,t.transaction_number,j.line_order,j.id`, id, start, end)
	if err != nil {
		return nil, err
	}
	sign := dec("1")
	if normal == "CREDIT" {
		sign = sign.Neg()
	}
	balance := dec(opening).Mul(sign)
	data := obj{"accountCode": code, "accountName": name, "openingBalance": number(balance), "entries": items}
	if details {
		data["account"] = obj{"id": id, "accountCode": code, "accountName": name, "normalBalance": normal}
	}
	dr, cr := dec("0"), dec("0")
	for _, item := range items {
		d, c := dec(item["debit"].(string)), dec(item["credit"].(string))
		delete(item, "debit")
		delete(item, "credit")
		dr = dr.Add(d)
		cr = cr.Add(c)
		balance = balance.Add(d.Sub(c).Mul(sign))
		item["debitAmount"] = number(d)
		item["creditAmount"] = number(c)
		item["runningBalance"] = number(balance)
	}
	data["closingBalance"] = number(balance)
	data["totalDebit"] = number(dr)
	data["totalCredit"] = number(cr)
	return data, nil
}
