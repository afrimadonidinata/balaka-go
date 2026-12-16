package web

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestTERCategories(t *testing.T) {
	gross := dec("10000000")
	for category, statuses := range map[string][]string{
		"A": {"TK_0", "TK_1", "K_0"},
		"B": {"TK_2", "TK_3", "K_1", "K_2"},
		"C": {"K_3", "K_I_0", "K_I_1", "K_I_2", "K_I_3"},
	} {
		for _, status := range statuses {
			got, err := monthlyTax(&gross, status)
			if err != nil || got.category != category {
				t.Errorf("%s got %s want %s: %v", status, got.category, category, err)
			}
		}
	}
	for _, status := range []string{"", "other"} {
		if _, err := monthlyTax(&gross, status); err == nil || !strings.Contains(err.Error(), "PTKP") {
			t.Error("missing PTKP validation", status)
		}
	}
}

func TestTERRates(t *testing.T) {
	status := map[string]string{"A": "TK_0", "B": "K_2", "C": "K_3"}
	for _, tc := range []struct{ category, gross, rate string }{
		{"B", "11253000", "2.5"}, {"B", "5000000", "0"}, {"A", "5000000", "0"},
		{"A", "10000000", "2"}, {"C", "6000000", "0"}, {"A", "2000000000", "34"},
		// TerCalculationTest.rateAtBracketEdges at f06fd530.
		{"A", "5400000", "0"},
		{"A", "5400001", "0.25"},
		{"A", "12500000", "4"},
		{"A", "12500001", "5"},
		{"A", "13750000", "5"},
		{"A", "13750001", "6"},
		{"A", "15100000", "6"},
		{"A", "15100001", "7"},
		{"A", "16950001", "8"},
		{"A", "19750001", "9"},
		{"A", "24150001", "10"},
		{"A", "30160000", "13"},
		{"A", "39100000", "15"},
		{"A", "103000000", "24"},
		{"A", "510000000", "30"},
		{"A", "1400000000", "33"},
		{"A", "1400000001", "34"},
		{"B", "6200000", "0"},
		{"B", "9200001", "1.5"},
		{"B", "11600001", "3"},
		{"B", "12600001", "4"},
		{"B", "13600001", "5"},
		{"B", "14950001", "6"},
		{"B", "21850001", "9"},
		{"B", "31450001", "13"},
		{"B", "109000000", "24"},
		{"B", "555000000", "30"},
		{"B", "1405000000", "33"},
		{"B", "1405000001", "34"},
		{"C", "6600000", "0"},
		{"C", "8850001", "1.25"},
		{"C", "11200000", "1.75"},
		{"C", "11200001", "2"},
		{"C", "12050001", "3"},
		{"C", "12950001", "4"},
		{"C", "14150001", "5"},
		{"C", "19500001", "8"},
		{"C", "32600001", "13"},
		{"C", "110000000", "24"},
		{"C", "561000000", "30"},
		{"C", "1419000000", "33"},
		{"C", "1419000001", "34"},
	} {
		gross := decimal.RequireFromString(tc.gross)
		got, err := monthlyTax(&gross, status[tc.category])
		if err != nil || got.category != tc.category || !got.rate.Equal(decimal.RequireFromString(tc.rate)) {
			t.Errorf("%s gross %s got %s want %s: %v", tc.category, tc.gross, got.rate, tc.rate, err)
		}
	}
}

func TestTERWithholding(t *testing.T) {
	zero, negative := decimal.Zero, dec("-1")
	for _, gross := range []*decimal.Decimal{nil, &zero, &negative} {
		got, err := monthlyTax(gross, "TK_0")
		if err != nil || !got.tax.IsZero() {
			t.Fatal("nonpositive income", got, err)
		}
	}
	for _, tc := range []struct{ gross, rate, tax string }{{"11253000", "2.5", "281325"}, {"5000000", "0", "0"}} {
		gross := dec(tc.gross)
		got, err := monthlyTax(&gross, "K_2")
		if err != nil || got.category != "B" || !got.rate.Equal(dec(tc.rate)) || !got.tax.Equal(dec(tc.tax)) {
			t.Error(tc, got, err)
		}
	}
}

func TestProgressivePPh21(t *testing.T) {
	for pkp, want := range map[int64]int64{
		-1000000: 0, 0: 0, 1000000: 50000, 60000000: 3000000, 60000001: 3000000,
		100000000: 9000000, 250000000: 31500000, 500000000: 94000000, 600000000: 124000000,
		5000000000: 1444000000, 6000000000: 1794000000,
	} {
		if got := progressiveTax(decimal.NewFromInt(pkp)); !got.Equal(decimal.NewFromInt(want)) {
			t.Errorf("PKP %d got %s want %d", pkp, got, want)
		}
	}
}

func TestAnnualPPh21Inputs(t *testing.T) {
	gross := dec("1000000")
	zero := decimal.Zero
	for _, tc := range []struct {
		gross, pension *decimal.Decimal
		status         string
	}{
		{&gross, &zero, ""}, {&gross, nil, "TK_0"}, {nil, &zero, "TK_0"}, {&gross, &zero, "unknown"},
	} {
		if _, err := annualTax(tc.gross, tc.pension, tc.status); err == nil {
			t.Error("accepted incomplete annual inputs")
		}
	}
}

func TestDecemberReconciliation(t *testing.T) {
	for _, tc := range []struct {
		name, status                                         string
		firstFour, lastEight, pension, paid                  string
		gross, costs, net, allowance, taxable, tax, december string
	}{
		{"salary change", "K_2", "11253000", "5000000", "0", "1125300", "85012000", "4250600", "80761400", "67500000", "13261000", "663050", "-462250"},
		{"constant", "TK_0", "10000000", "10000000", "0", "2200000", "120000000", "6000000", "114000000", "54000000", "60000000", "3000000", "800000"},
		{"low income", "K_I_3", "6000000", "6000000", "0", "50000", "72000000", "3600000", "68400000", "126000000", "0", "0", "-50000"},
		{"pension", "TK_0", "15000000", "15000000", "4865688", "9900000", "180000000", "6000000", "169134312", "54000000", "115134000", "11270100", "1370100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			months := make([]decimal.Decimal, 12)
			for i := range months {
				months[i] = dec(tc.lastEight)
				if i < 4 {
					months[i] = dec(tc.firstFour)
				}
			}
			a, balance, err := decemberTax(months, dec(tc.pension), tc.status, dec(tc.paid))
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range []struct {
				name string
				got  decimal.Decimal
				want string
			}{
				{"gross", a.gross, tc.gross}, {"costs", a.costs, tc.costs}, {"pension", a.pension, tc.pension}, {"net", a.net, tc.net},
				{"PTKP", a.allowance, tc.allowance}, {"PKP", a.taxable, tc.taxable}, {"annual", a.tax, tc.tax}, {"December", balance, tc.december},
			} {
				if !field.got.Equal(decimal.RequireFromString(field.want)) {
					t.Errorf("%s got %s want %s", field.name, field.got, field.want)
				}
			}
		})
	}
}
