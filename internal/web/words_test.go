package web

import (
	"github.com/shopspring/decimal"
	"testing"
)

// Java AmountToWordsUtilTest, plus the half-rupiah boundary.
func TestAmountToWords(t *testing.T) {
	if got := amountToWords(nil); got != "nol rupiah" {
		t.Errorf("nil: %q", got)
	}
	for _, tc := range []struct{ amount, want string }{
		{"1", "Satu rupiah"},
		{"5", "Lima rupiah"},
		{"9", "Sembilan rupiah"},
		{"10", "Sepuluh rupiah"},
		{"11", "Sebelas rupiah"},
		{"12", "Dua belas rupiah"},
		{"15", "Lima belas rupiah"},
		{"19", "Sembilan belas rupiah"},
		{"20", "Dua puluh rupiah"},
		{"25", "Dua puluh lima rupiah"},
		{"50", "Lima puluh rupiah"},
		{"99", "Sembilan puluh sembilan rupiah"},
		{"100", "Seratus rupiah"},
		{"150", "Seratus lima puluh rupiah"},
		{"200", "Dua ratus rupiah"},
		{"500", "Lima ratus rupiah"},
		{"999", "Sembilan ratus sembilan puluh sembilan rupiah"},
		{"1000", "Seribu rupiah"},
		{"1500", "Seribu lima ratus rupiah"},
		{"2000", "Dua ribu rupiah"},
		{"5000", "Lima ribu rupiah"},
		{"10000", "Sepuluh ribu rupiah"},
		{"100000", "Seratus ribu rupiah"},
		{"500000", "Lima ratus ribu rupiah"},
		{"1000000", "Satu juta rupiah"},
		{"5000000", "Lima juta rupiah"},
		{"10000000", "Sepuluh juta rupiah"},
		{"100000000", "Seratus juta rupiah"},
		{"1000000000", "Satu miliar rupiah"},
		{"5000000000", "Lima miliar rupiah"},
		{"10000000000", "Sepuluh miliar rupiah"},
		{"1000000000000", "Satu triliun rupiah"},
		{"13", "Tiga belas rupiah"},
		{"14", "Empat belas rupiah"},
		{"16", "Enam belas rupiah"},
		{"17", "Tujuh belas rupiah"},
		{"18", "Delapan belas rupiah"},
		{"30", "Tiga puluh rupiah"},
		{"40", "Empat puluh rupiah"},
		{"60", "Enam puluh rupiah"},
		{"70", "Tujuh puluh rupiah"},
		{"80", "Delapan puluh rupiah"},
		{"90", "Sembilan puluh rupiah"},
		{"123", "Seratus dua puluh tiga rupiah"},
		{"250", "Dua ratus lima puluh rupiah"},
		{"311", "Tiga ratus sebelas rupiah"},
		{"415", "Empat ratus lima belas rupiah"},
		{"1001", "Seribu satu rupiah"},
		{"1999", "Seribu sembilan ratus sembilan puluh sembilan rupiah"},
		{"12345", "Dua belas ribu tiga ratus empat puluh lima rupiah"},
		{"100001", "Seratus ribu satu rupiah"},
		{"1500000", "Satu juta lima ratus ribu rupiah"},
		{"2100500", "Dua juta seratus ribu lima ratus rupiah"},
		{"1500000000", "Satu miliar lima ratus juta rupiah"},
		{"2000000001", "Dua miliar satu rupiah"},
		{"1500000000000", "Satu triliun lima ratus miliar rupiah"},
		{"2000000000001", "Dua triliun satu rupiah"},
		{"0", "nol rupiah"},
		{"-1", ""},
		{"9223372036854775808", ""},
		{"1234567", "Satu juta dua ratus tiga puluh empat ribu lima ratus enam puluh tujuh rupiah"},
		{"7500000", "Tujuh juta lima ratus ribu rupiah"},
		{"1500.75", "Seribu lima ratus satu rupiah"},
		{"1500.25", "Seribu lima ratus rupiah"},
		{"1500.50", "Seribu lima ratus satu rupiah"},
		{"2500000000000", "Dua triliun lima ratus miliar rupiah"},
		{"0.49", "nol rupiah"},
	} {
		value := decimal.RequireFromString(tc.amount)
		if got := amountToWords(&value); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.amount, got, tc.want)
		}
	}
}
