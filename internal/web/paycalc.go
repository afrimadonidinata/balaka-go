package web

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

func percent(v decimal.Decimal, rate string) decimal.Decimal {
	return v.Mul(dec(rate)).Shift(-2).Round(0)
}

type terResult struct {
	category  string
	rate, tax decimal.Decimal
}

func monthlyTax(gross *decimal.Decimal, status string) (terResult, error) {
	var cat string
	switch status {
	case "TK_0", "TK_1", "K_0":
		cat = "A"
	case "TK_2", "TK_3", "K_1", "K_2":
		cat = "B"
	case "K_3", "K_I_0", "K_I_1", "K_I_2", "K_I_3":
		cat = "C"
	default:
		return terResult{}, fmt.Errorf("status PTKP tidak valid: %q", status)
	}
	if gross == nil || !gross.IsPositive() {
		return terResult{category: cat}, nil
	}
	// Java looks up the rate in whole rupiah, then taxes the full amount.
	whole := gross.Truncate(0)
	for _, b := range terTables[cat] {
		if whole.LessThanOrEqual(decimal.NewFromInt(b.max)) {
			return terResult{cat, dec(b.rate), percent(*gross, b.rate)}, nil
		}
	}
	return terResult{}, fmt.Errorf("bruto di luar tabel TER")
}

type annualResult struct {
	gross, costs, pension, net, allowance, taxable, tax decimal.Decimal
}

func annualTax(gross, pension *decimal.Decimal, status string) (annualResult, error) {
	allowance, ok := ptkp[status]
	if !ok {
		return annualResult{}, fmt.Errorf("status PTKP tidak valid: %q", status)
	}
	if gross == nil || pension == nil {
		return annualResult{}, fmt.Errorf("penghasilan bruto dan iuran pensiun wajib diisi")
	}
	result := annualResult{gross: *gross, pension: *pension, allowance: decimal.NewFromInt(allowance)}
	result.costs = decimal.Min(percent(*gross, "5"), dec("6000000"))
	result.net = gross.Sub(result.costs).Sub(*pension)
	result.taxable = decimal.Max(decimal.Zero, result.net.Sub(result.allowance)).Shift(-3).Floor().Shift(3)
	result.tax = progressiveTax(result.taxable)
	return result, nil
}

// A negative December balance refunds excess withholding.
func decemberTax(amounts []decimal.Decimal, pension decimal.Decimal, status string, paid decimal.Decimal) (annualResult, decimal.Decimal, error) {
	gross := decimal.Zero
	for _, amount := range amounts {
		gross = gross.Add(amount)
	}
	annual, err := annualTax(&gross, &pension, status)
	if err != nil {
		return annualResult{}, decimal.Zero, err
	}
	return annual, annual.tax.Sub(paid), nil
}

func progressiveTax(taxable decimal.Decimal) decimal.Decimal {
	result := decimal.Zero
	for _, b := range [][2]string{{"60000000", "5"}, {"190000000", "15"}, {"250000000", "25"}, {"4500000000", "30"}} {
		if !taxable.IsPositive() {
			return result
		}
		part := decimal.Min(taxable, dec(b[0]))
		result = result.Add(percent(part, b[1]))
		taxable = taxable.Sub(part)
	}
	return result.Add(percent(taxable, "35"))
}

var jpLimits = []struct{ From, Amount string }{
	{"2026-03", "11086300"}, {"2025-03", "10547400"}, {"2024-03", "10042300"},
}

func jpLimit(period string) (decimal.Decimal, string, error) {
	if _, err := time.Parse("2006-01", period); err != nil {
		return decimal.Zero, "", err
	}
	for _, limit := range jpLimits {
		if period >= limit.From {
			return dec(limit.Amount), limit.From, nil
		}
	}
	return decimal.Zero, "", fmt.Errorf("batas upah JP belum tersedia untuk %s", period)
}

func jpCeiling(period string) (decimal.Decimal, error) {
	v, _, err := jpLimit(period)
	return v, err
}

var healthLimit = dec("12000000")
var jkkRates = map[string]string{"1": "0.24", "2": "0.54", "3": "0.89", "4": "1.27", "5": "1.74"}

// Keys match the named parameters in the payroll_details insert.
type bpjs map[string]decimal.Decimal

func (c bpjs) company() decimal.Decimal {
	return decimal.Sum(c["hc"], c["jkk"], c["jkm"], c["tc"], c["pc"])
}
func (c bpjs) employee() decimal.Decimal { return decimal.Sum(c["he"], c["te"], c["pe"]) }
func (c bpjs) total() decimal.Decimal    { return c.company().Add(c.employee()) }

func contributions(salary *decimal.Decimal, period, risk string) (bpjs, error) {
	if salary == nil || !salary.IsPositive() {
		return bpjs{}, nil
	}
	base := *salary
	jp := decimal.Zero
	if period < "2015-07" {
		if _, err := time.Parse("2006-01", period); err != nil {
			return nil, err
		}
	} else {
		ceiling, err := jpCeiling(period)
		if err != nil {
			return nil, err
		}
		jp = decimal.Min(base, ceiling)
	}
	health := decimal.Min(base, healthLimit)
	if jkkRates[risk] == "" {
		risk = "1"
	}
	return bpjs{
		"hc": percent(health, "4"), "he": percent(health, "1"),
		"jkk": percent(base, jkkRates[risk]), "jkm": percent(base, "0.3"),
		"tc": percent(base, "3.7"), "te": percent(base, "2"),
		"pc": percent(jp, "2"), "pe": percent(jp, "1"),
	}, nil
}
