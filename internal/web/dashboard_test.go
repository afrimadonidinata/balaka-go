package web

import "testing"

func TestDashboardMillions(t *testing.T) {
	n := defaultNumbers()
	n.Compact = true
	for raw, want := range map[string]string{
		"0":                     "0,0",
		"1234500000":            "1.234,5",
		"-1234500000":           "(1.234,5)",
		"999950000":             "1.000,0",
		"999949999.99":          "999,9",
		"123456789012345678.90": "123.456.789.012,3",
	} {
		if got := n.KPI(raw); got != "Rp "+want+" jt" {
			t.Errorf("dashboardMillions(%s) = %s, want %s", raw, got, want)
		}
	}
}

func TestRegionalFormats(t *testing.T) {
	for i, want := range []string{"1.234.567,89", "1,234,567.89", "1 234 567,89", "1 234 567.89", "1’234’567.89", "12,34,567.89", "١٬٢٣٤٬٥٦٧٫٨٩"} {
		p := regionalPresets[i]
		n := defaultNumbers()
		n.Locale, n.Group, n.Point = p.Code, p.Group, p.Point
		if !n.valid() || n.Number("1234567.89") != want {
			t.Error(p, n.Number("1234567.89"))
		}
	}
	n := defaultNumbers()
	n.Trim = false
	n.Negative = "trailing"
	n.Currency = "after"
	if got := n.Money("-99999999999999999.995"); got != "100.000.000.000.000.000,00- Rp" {
		t.Error(got)
	}
	n.Zero = "dash"
	if n.Money("-0.004") != "—" {
		t.Fatal("negative zero")
	}
	n.Point = n.Group
	if n.valid() {
		t.Fatal("ambiguous separators")
	}
}
