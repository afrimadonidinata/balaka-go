package web

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var salaryInput = regexp.MustCompile("^[0-9]{1,18}$")

type calcOption struct{ Value, Label string }

func calcOptions(bp bool) []calcOption {
	var options []calcOption
	if bp {
		for i, label := range []string{"Sangat Rendah (IT, Jasa)", "Rendah (Retail, Perdagangan)", "Sedang (Manufaktur Ringan)", "Tinggi (Konstruksi)", "Sangat Tinggi (Pertambangan)"} {
			k := strconv.Itoa(i + 1)
			options = append(options, calcOption{k, "Kelas " + k + " - Risiko " + label + " - " + jkkRates[k] + "%"})
		}
	} else {
		for i, prefix := range []string{"TK", "K", "K_I"} {
			desc := []string{"Tidak Kawin", "Kawin", "Kawin penghasilan istri digabung"}[i]
			for n, count := range []string{"tanpa", "1", "2", "3"} {
				k := fmt.Sprintf("%s_%d", prefix, n)
				options = append(options, calcOption{k, strings.ReplaceAll(k, "_", "/") + " - " + desc + " " + count + " tanggungan"})
			}
		}
	}
	return options
}

func calcMoney(v decimal.Decimal) string { return "Rp " + strings.ReplaceAll(rupiah(v), ".", ",") }

func calculatorRupiah(v decimal.Decimal) string { return "Rp " + rupiah(v) }

func (s *Server) calculator(w http.ResponseWriter, r *http.Request) {
	path, post := strings.CutSuffix(r.URL.Path, "/calculate")
	if post != (r.Method == "POST") {
		s.fail(w, 405)
		return
	}
	bp := path == "/bpjs-calculator"
	title, field, label := "Kalkulator PPh 21 — Metode TER", "ptkpStatus", "Status PTKP"
	period := time.Now().Format("2006-01")
	d := map[string]any{"Calculator": path, "BP": bp, "Options": calcOptions(bp)}
	var limit decimal.Decimal
	if bp {
		title, field, label = "Kalkulator BPJS", "riskClass", "Kelas risiko JKK"
		v, from, err := jpLimit(period)
		if err != nil {
			s.fail(w, 500)
			return
		}
		limit = v
		d["Limit"], d["From"] = rupiah(v), from
	}
	d["Field"], d["Label"] = field, label
	if post {
		raw, k := r.PostForm.Get("salary"), r.PostForm.Get(field)
		if !bp && k == "" {
			k = "TK_0"
		}
		if !salaryInput.MatchString(raw) || bp && jkkRates[k] == "" {
			s.fail(w, 400)
			return
		}
		salary := dec(raw)
		d["Salary"], d["Selected"], d["Gross"] = raw, k, calculatorRupiah(salary)
		if bp {
			c, err := contributions(&salary, period, k)
			if err != nil {
				s.fail(w, 500)
				return
			}
			for _, key := range []string{"hc", "he", "tc", "te", "pc", "pe", "jkk", "jkm"} {
				d[key] = calculatorRupiah(c[key])
			}
			d["Company"], d["Employee"], d["Total"] = calculatorRupiah(c.company()), calculatorRupiah(c.employee()), calculatorRupiah(c.total())
			d["Rate"] = jkkRates[k] + "%"
			if salary.GreaterThan(limit) {
				d["JP"] = calculatorRupiah(limit)
			}
			if salary.GreaterThan(healthLimit) {
				d["Health"] = calculatorRupiah(healthLimit)
			}
		} else {
			t, err := monthlyTax(&salary, k)
			if err != nil {
				s.fail(w, 400)
				return
			}
			d["Category"], d["Rate"], d["Tax"] = t.category, t.rate.StringFixed(2)+"%", calculatorRupiah(t.tax)
		}
	}
	s.accountPage(w, r, title, d, 200)
}
