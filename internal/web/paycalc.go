package web

import (
	"github.com/shopspring/decimal"
)

func percent(v decimal.Decimal, rate string) decimal.Decimal {
	return v.Mul(dec(rate)).Shift(-2).Round(0)
}
func monthlyTax(v decimal.Decimal, status string) decimal.Decimal {
	cat := "C"
	switch status {
	case "TK_0", "TK_1", "K_0":
		cat = "A"
	case "TK_2", "TK_3", "K_1", "K_2":
		cat = "B"
	}
	for _, b := range terTables[cat] {
		if v.IntPart() <= b.max {
			return percent(v, b.rate)
		}
	}
	return decimal.Zero
}
func annualTax(gross, pension decimal.Decimal, status string) decimal.Decimal {
	costs := decimal.Min(percent(gross, "5"), dec("6000000"))
	taxable := gross.Sub(costs).Sub(pension).Sub(decimal.NewFromInt(ptkp[status])).Shift(-3).Floor().Shift(3)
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
func contributions(base decimal.Decimal, period, risk string) map[string]decimal.Decimal {
	ceiling := "10042300"
	if period >= "2026-03" {
		ceiling = "11086300"
	} else if period >= "2025-03" {
		ceiling = "10547400"
	}
	health := decimal.Min(base, dec("12000000"))
	jp := decimal.Min(base, dec(ceiling))
	rates := map[string]string{"1": "0.24", "2": "0.54", "3": "0.89", "4": "1.27", "5": "1.74"}
	return map[string]decimal.Decimal{"hc": percent(health, "4"), "he": percent(health, "1"), "jkk": percent(base, rates[risk]), "jkm": percent(base, "0.3"), "tc": percent(base, "3.7"), "te": percent(base, "2"), "pc": percent(jp, "2"), "pe": percent(jp, "1")}
}
