package web

import "testing"

func TestDashboardMillions(t *testing.T) {
	for raw, want := range map[string]string{
		"0":                     "0,0",
		"1234500000":            "1.234,5",
		"-1234500000":           "(1.234,5)",
		"999950000":             "1.000,0",
		"999949999.99":          "999,9",
		"123456789012345678.90": "123.456.789.012,3",
	} {
		if got := dashboardMillions(raw); got != want {
			t.Errorf("dashboardMillions(%s) = %s, want %s", raw, got, want)
		}
	}
}
