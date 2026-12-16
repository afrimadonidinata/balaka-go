package web

import (
	"strings"

	"github.com/shopspring/decimal"
)

// amountToWords rounds once, after tax, to whole rupiah.
// Omit the optional printed line for negative totals or amounts outside int64.
func amountToWords(amount *decimal.Decimal) string {
	if amount == nil {
		return "nol rupiah"
	}
	n := amount.Round(0).BigInt()
	if n.Sign() == 0 {
		return "nol rupiah"
	}
	if !n.IsInt64() {
		return ""
	}
	value := n.Int64()
	if value < 0 {
		return ""
	}
	words := indonesianNumber(value)
	return strings.ToUpper(words[:1]) + words[1:] + " rupiah"
}

func indonesianNumber(n int64) string {
	units := [...]string{"", "satu", "dua", "tiga", "empat", "lima", "enam", "tujuh", "delapan", "sembilan", "sepuluh", "sebelas"}
	if n < 12 {
		return units[n]
	}
	if n < 20 {
		return units[n-10] + " belas"
	}
	for _, scale := range []struct {
		value int64
		name  string
	}{
		{1_000_000_000_000, "triliun"}, {1_000_000_000, "miliar"}, {1_000_000, "juta"}, {1000, "ribu"}, {100, "ratus"}, {10, "puluh"},
	} {
		if n < scale.value {
			continue
		}
		count := n / scale.value
		prefix := indonesianNumber(count) + " " + scale.name
		if count == 1 && (scale.value == 100 || scale.value == 1000) {
			prefix = "se" + scale.name
		}
		if rest := n % scale.value; rest != 0 {
			prefix += " " + indonesianNumber(rest)
		}
		return prefix
	}
	return ""
}
