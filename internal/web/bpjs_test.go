package web

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestBPJSComponents(t *testing.T) {
	for _, tc := range []struct {
		salary                           int64
		hc, he, jkk, jkm, tc, te, pc, pe int64
	}{
		{1000000, 40000, 10000, 2400, 3000, 37000, 20000, 20000, 10000},
		{4900000, 196000, 49000, 11760, 14700, 181300, 98000, 98000, 49000},
		{8000000, 320000, 80000, 19200, 24000, 296000, 160000, 160000, 80000},
		{10000000, 400000, 100000, 24000, 30000, 370000, 200000, 200000, 100000},
		{12000000, 480000, 120000, 28800, 36000, 444000, 240000, 200846, 100423},
		{15000000, 480000, 120000, 36000, 45000, 555000, 300000, 200846, 100423},
		{20000000, 480000, 120000, 48000, 60000, 740000, 400000, 200846, 100423},
		{50000000, 480000, 120000, 120000, 150000, 1850000, 1000000, 200846, 100423},
	} {
		base := decimal.NewFromInt(tc.salary)
		c, err := contributions(&base, "2024-06", "1")
		if err != nil {
			t.Fatal(err)
		}
		for component, want := range map[string]int64{"hc": tc.hc, "he": tc.he, "jkk": tc.jkk, "jkm": tc.jkm, "tc": tc.tc, "te": tc.te, "pc": tc.pc, "pe": tc.pe} {
			if !c[component].Equal(decimal.NewFromInt(want)) {
				t.Errorf("%d %s got %s want %d", tc.salary, component, c[component], want)
			}
		}
		company := decimal.NewFromInt(tc.hc + tc.jkk + tc.jkm + tc.tc + tc.pc)
		employee := decimal.NewFromInt(tc.he + tc.te + tc.pe)
		if !c.company().Equal(company) || !c.employee().Equal(employee) || !c.total().Equal(company.Add(employee)) {
			t.Errorf("totals for %d: %v", tc.salary, c)
		}
	}
}

func TestBPJSRiskClass(t *testing.T) {
	salary := dec("10000000")
	for risk, want := range map[string]int64{"1": 24000, "2": 54000, "3": 89000, "4": 127000, "5": 174000, "99": 24000, "": 24000} {
		c, err := contributions(&salary, "2024-06", risk)
		if err != nil || !c["jkk"].Equal(decimal.NewFromInt(want)) {
			t.Errorf("risk %q got %s want %d: %v", risk, c["jkk"], want, err)
		}
	}
}

func TestBPJSNonpositive(t *testing.T) {
	zero, negative := decimal.Zero, dec("-5000000")
	for _, salary := range []*decimal.Decimal{nil, &zero, &negative} {
		c, err := contributions(salary, "2024-06", "1")
		if err != nil || !c.total().IsZero() || !c.employee().IsZero() || !c.company().IsZero() || !c["hc"].IsZero() || !c["he"].IsZero() {
			t.Error(salary, c, err)
		}
	}
}

func TestJPHistory(t *testing.T) {
	salary := dec("15000000")
	for _, tc := range []struct{ period, ceiling, company, employee string }{
		{"2024-03", "10042300", "200846", "100423"},
		{"2025-02", "10042300", "200846", "100423"},
		{"2025-03", "10547400", "210948", "105474"},
		{"2026-02", "10547400", "210948", "105474"},
		{"2026-03", "11086300", "221726", "110863"},
		{"2027-03", "11086300", "221726", "110863"},
	} {
		limit, err := jpCeiling(tc.period)
		if err != nil || !limit.Equal(dec(tc.ceiling)) {
			t.Error(tc.period, limit, err)
		}
		c, err := contributions(&salary, tc.period, "1")
		if err != nil || !c["pc"].Equal(dec(tc.company)) || !c["pe"].Equal(dec(tc.employee)) {
			t.Error(tc, c, err)
		}
	}
	c, err := contributions(&salary, "2015-06", "1")
	if err != nil || !c["pc"].IsZero() || !c["pe"].IsZero() || !c["te"].Equal(dec("300000")) {
		t.Error(c, err)
	}
	if _, err := jpCeiling("2024-02"); err == nil || !strings.Contains(err.Error(), "2024-02") {
		t.Error("missing ceiling", err)
	}
	salary = dec("5000000")
	for _, period := range []string{"", "2015-07", "2024-02", "2025-13"} {
		if _, err := contributions(&salary, period, "1"); err == nil {
			t.Errorf("accepted unsupported period %q", period)
		}
	}
}
