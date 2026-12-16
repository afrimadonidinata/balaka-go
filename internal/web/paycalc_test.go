package web

import "testing"

func TestPayrollCalculation(t *testing.T) {
	for _, test := range []struct{ status, amount, tax string }{{"TK_0", "5400000", "0"}, {"TK_0", "5400001", "13500"}, {"TK_0", "10000000", "200000"}, {"K_1", "6200000", "0"}, {"K_3", "6600000", "0"}} {
		gross := dec(test.amount)
		if got, err := monthlyTax(&gross, test.status); err != nil || !got.tax.Equal(dec(test.tax)) {
			t.Error(test, got)
		}
	}
	gross, pension := dec("120000000"), dec("3600000")
	if got, err := annualTax(&gross, &pension, "TK_0"); err != nil || !got.tax.Equal(dec("2820000")) {
		t.Error(got)
	}
	for _, test := range []struct{ period, jp string }{{"2025-02", "100423"}, {"2025-03", "105474"}, {"2026-03", "110863"}} {
		base := dec("15000000")
		c, err := contributions(&base, test.period, "3")
		if err != nil {
			t.Fatal(err)
		}
		if !c["pe"].Equal(dec(test.jp)) || !c["hc"].Equal(dec("480000")) || !c["jkk"].Equal(dec("133500")) {
			t.Error(test, c)
		}
	}
}
