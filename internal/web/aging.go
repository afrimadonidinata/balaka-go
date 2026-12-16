package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/shopspring/decimal"
)

type agingAmounts [6]decimal.Decimal

func (a agingAmounts) Display() []string {
	var result []string
	for _, v := range a {
		result = append(result, calcMoney(v.RoundBank(0)))
	}
	return result
}

type agingRow struct {
	Code, Name string
	Amounts    agingAmounts
}

// As in AgingReportService, the date ages today's outstanding balances.
// It does not rewind payments or document status.
const agingSQL = `
WITH balances AS (
 SELECT p.code,p.name,$1::date-d.due_date AS days,
 d.amount+d.tax_amount-coalesce(sum(x.amount),0) AS balance
 FROM DOCs d JOIN PARTYs p ON p.id=d.id_PARTY
 LEFT JOIN DOC_payments x ON x.id_DOC=d.id
 WHERE d.status IN ('READY','PARTIAL','OVERDUE')
 GROUP BY d.id,p.code,p.name
)
SELECT code,name,
 coalesce(sum(balance) FILTER (WHERE days<=0),0),
 coalesce(sum(balance) FILTER (WHERE days BETWEEN 1 AND 30),0),
 coalesce(sum(balance) FILTER (WHERE days BETWEEN 31 AND 60),0),
 coalesce(sum(balance) FILTER (WHERE days BETWEEN 61 AND 90),0),
 coalesce(sum(balance) FILTER (WHERE days>90),0),
 sum(balance)
FROM balances GROUP BY code,name ORDER BY name,code`

func (s *Server) aging(w http.ResponseWriter, r *http.Request, roles []string) {
	if !security.Can(roles, "REPORT_VIEW") {
		s.fail(w, 403)
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	raw := r.URL.Query().Get("asOfDate")
	if raw == "" {
		raw = time.Now().Format(time.DateOnly)
	}
	date, err := time.Parse(time.DateOnly, raw)
	if err != nil || date.Year() == 0 {
		s.fail(w, 400)
		return
	}
	kind := strings.TrimPrefix(r.URL.Path, "/reports/aging/")
	title, doc, party, status := "Umur Piutang", "invoice", "client", "SENT"
	if kind == "payables" {
		title, doc, party, status = "Umur Hutang", "bill", "vendor", "APPROVED"
	}
	query := strings.NewReplacer("DOC", doc, "PARTY", party, "READY", status).Replace(agingSQL)
	rows, err := s.db.Query(r.Context(), query, date)
	if err != nil {
		s.fail(w, 500)
		return
	}
	defer rows.Close()
	var report []agingRow
	var totals agingAmounts
	for rows.Next() {
		var row agingRow
		a := &row.Amounts
		if err := rows.Scan(&row.Code, &row.Name, &a[0], &a[1], &a[2], &a[3], &a[4], &a[5]); err != nil {
			s.fail(w, 500)
			return
		}
		for i, v := range a {
			totals[i] = totals[i].Add(v)
		}
		report = append(report, row)
	}
	if rows.Err() != nil {
		s.fail(w, 500)
		return
	}
	months := [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	s.accountPage(w, r, title, map[string]any{
		"Aging": kind, "AsOf": raw, "DateLabel": date.Format("2 ") + months[date.Month()] + date.Format(" 2006"),
		"Rows": report, "Totals": totals.Display(), "Labels": []string{"Belum jatuh tempo", "1–30 hari", "31–60 hari", "61–90 hari", ">90 hari", "Total"},
	}, 200)
}
