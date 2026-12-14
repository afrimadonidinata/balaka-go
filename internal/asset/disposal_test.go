package asset

import (
	"github.com/shopspring/decimal"
	"strings"
	"testing"
)

func amount(s string) *decimal.Decimal {
	if s == "" {
		return nil
	}
	d := decimal.RequireFromString(s)
	return &d
}

func TestDisposalTaxCalculator(t *testing.T) {
	for _, c := range []struct {
		name                                          string
		kind                                          DisposalType
		proceeds, book, gain, income, correction, ppn string
	}{
		{"saleWithGain", Sold, "13000000", "11500000", "1500000", "1500000", "0", "1430000"},
		{"saleWithLoss", Sold, "1234.57", "2000", "-765.43", "-765.43", "0", "135.80"},
		{"saleAtBookValue", Sold, "5000", "5000", "0", "0", "0", "550"},
		{"gift", Gifted, "", "11500000", "-11500000", "0", "11500000", ""},
		{"writeOff", WrittenOff, "0", "6000000", "-6000000", "-6000000", "0", ""},
		{"transfer", Transferred, "", "6000000", "-6000000", "", "", ""},
		{"halfCent", Sold, "0.50", "0", "0.50", "0.50", "0", "0.06"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, err := Calculate(c.kind, amount(c.proceeds), amount(c.book), decimal.NewFromInt(11))
			if err != nil {
				t.Fatal(err)
			}
			check := func(field string, got *decimal.Decimal, want string) {
				t.Helper()
				if (got == nil) != (want == "") || got != nil && !got.Equal(*amount(want)) {
					t.Errorf("%s: got %v, want %q", field, got, want)
				}
			}
			check("gain", &e.GainLoss, c.gain)
			check("income", e.TaxableIncomeEffect, c.income)
			check("correction", e.FiscalCorrection, c.correction)
			check("ppn", e.EstimatedPPN, c.ppn)
			if c.kind != Sold {
				check("proceeds", &e.Proceeds, "0")
			}
			if c.kind != Transferred && !strings.Contains(e.Note, "belum diverifikasi") {
				t.Error("missing tax disclaimer")
			}
		})
	}
	t.Run("validation", func(t *testing.T) {
		for _, c := range []struct {
			kind      DisposalType
			p, b, msg string
		}{
			{Sold, "", "100", "Hasil penjualan wajib"}, {Sold, "0", "100", "Hasil penjualan wajib"},
			{Gifted, "1", "100", "hanya untuk tipe SOLD"}, {WrittenOff, "1", "100", "hanya untuk tipe SOLD"},
			{Transferred, "1", "100", "hanya untuk tipe SOLD"}, {"", "", "100", "Tipe pelepasan wajib"}, {Gifted, "", "", "Nilai buku wajib"},
		} {
			_, err := Calculate(c.kind, amount(c.p), amount(c.b), decimal.NewFromInt(11))
			if err == nil || !strings.Contains(err.Error(), c.msg) {
				t.Errorf("%v: got %v", c, err)
			}
		}
	})
}
