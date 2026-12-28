package web

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/shopspring/decimal"
)

type agingAmounts [6]decimal.Decimal

func (a agingAmounts) Display() []string {
	var result []string
	for _, v := range a {
		text := calcMoney(v.Truncate(0))
		if !v.Equal(v.Truncate(0)) {
			_, fraction, _ := strings.Cut(v.StringFixed(2), ".")
			text += "." + fraction
		}
		result = append(result, text)
	}
	return result
}

type agingRow struct {
	Code, Name string
	Amounts    agingAmounts
}

type agingItem struct {
	Code, Name, Number, Recognized, Due string
	Gross, Balance                      decimal.Decimal
	Days                                int
}
type agingReport struct {
	AsOfDate               string
	Rows                   []agingRow
	Items                  []agingItem
	Totals                 agingAmounts
	Configured, Incomplete bool
	Ledger, Difference     *decimal.Decimal
}

func (r *agingReport) add(item agingItem) {
	r.Items = append(r.Items, item)
	n := len(r.Rows)
	if n == 0 || r.Rows[n-1].Code != item.Code {
		r.Rows = append(r.Rows, agingRow{Code: item.Code, Name: item.Name})
	}
	bucket := 0
	for _, bound := range []int{0, 30, 60, 90} {
		if item.Days > bound {
			bucket++
		}
	}
	a := &r.Rows[len(r.Rows)-1].Amounts
	for _, i := range []int{bucket, 5} {
		a[i] = a[i].Add(item.Balance)
		r.Totals[i] = r.Totals[i].Add(item.Balance)
	}
}

var agingLabels = []string{"Belum jatuh tempo", "1–30 hari", "31–60 hari", "61–90 hari", ">90 hari", "Total"}

func csvLabel(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed != "" && strings.ContainsAny(trimmed[:1], "=+-@") {
		return "'" + s
	}
	return s
}

func (r agingReport) export(w http.ResponseWriter, kind string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+kind+"-"+r.AsOfDate+".csv")
	c := csv.NewWriter(w)
	defer c.Flush()
	c.Write([]string{"Tanggal acuan", r.AsOfDate})
	c.Write(append([]string{"Kode", "Nama"}, agingLabels...))
	for _, row := range append(r.Rows, agingRow{Name: "Total", Amounts: r.Totals}) {
		line := []string{csvLabel(row.Code), csvLabel(row.Name)}
		for _, amount := range row.Amounts {
			line = append(line, amount.StringFixed(2))
		}
		c.Write(line)
	}
	if r.Configured {
		c.Write([]string{"Buku besar", r.Ledger.StringFixed(2), "Selisih", r.Difference.StringFixed(2)})
	} else {
		c.Write([]string{"Akun belum diatur"})
	}
	if r.Incomplete {
		c.Write([]string{"Riwayat tidak lengkap"})
	}
	c.Write([]string{"Kode", "Nama", "Nomor", "Pengakuan", "Jatuh tempo", "Hari lewat", "Bruto", "Saldo"})
	for _, d := range r.Items {
		c.Write([]string{csvLabel(d.Code), csvLabel(d.Name), csvLabel(d.Number), d.Recognized, d.Due, strconv.Itoa(max(0, d.Days)), d.Gross.StringFixed(2), d.Balance.StringFixed(2)})
	}
}

func (s *Server) aging(w http.ResponseWriter, r *http.Request, roles []string) {
	if !security.Can(roles, "REPORT_VIEW") {
		s.fail(w, 403)
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	api := strings.HasPrefix(r.URL.Path, "/reports/api/")
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/reports/"), "api/")
	kind, mode, _ := strings.Cut(strings.TrimPrefix(path, "aging/"), "/")
	if (kind != "receivables" && kind != "payables") || (mode != "" && (api || mode != "export/csv" && mode != "print")) {
		s.fail(w, 404)
		return
	}
	if mode == "export/csv" && !security.Can(roles, "REPORT_EXPORT") {
		s.fail(w, 403)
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
	title := "Umur Piutang"
	if kind == "payables" {
		title = "Umur Hutang"
	}
	query := agingNames(kind == "receivables").Replace(agingSQL)
	rows, err := s.db.Query(r.Context(), query, date)
	if err != nil {
		s.fail(w, 500)
		return
	}
	defer rows.Close()
	report := agingReport{AsOfDate: raw, Rows: []agingRow{}, Items: []agingItem{}}
	var ledger decimal.Decimal
	for rows.Next() {
		var d agingItem
		if err := rows.Scan(&report.Configured, &ledger, &report.Incomplete, &d.Code, &d.Name, &d.Number, &d.Recognized, &d.Due, &d.Gross, &d.Balance, &d.Days); err != nil {
			s.fail(w, 500)
			return
		}
		if d.Balance.IsPositive() {
			report.add(d)
		}
	}
	if rows.Err() != nil {
		s.fail(w, 500)
		return
	}
	if report.Configured {
		diff := report.Totals[5].Sub(ledger)
		report.Ledger, report.Difference = &ledger, &diff
	}
	if api {
		respond(w, 200, report)
		return
	}
	if mode == "export/csv" {
		report.export(w, kind)
		return
	}
	months := [...]string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
	s.accountPage(w, r, title, map[string]any{
		"Aging": kind, "AsOf": raw, "DateLabel": date.Format("2 ") + months[date.Month()] + date.Format(" 2006"),
		"Rows": report.Rows, "Totals": report.Totals.Display(), "Labels": agingLabels, "Report": report, "Export": security.Can(roles, "REPORT_EXPORT"), "Printing": mode == "print",
	}, 200)
}
