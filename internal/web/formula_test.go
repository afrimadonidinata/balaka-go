package web

import "testing"

func TestFormula(t *testing.T) {
	vars := map[string]string{"amount": "3000025", "principal": "500", "interest": "60", "adminFee": "5"}
	for expr, want := range map[string]string{"": "3000025", "AMOUNT": "3000025", "amount * 0.11": "330003", "amount * 0.02": "60001", "amount / 3": "1000008", "principal + interest + adminFee": "565", "amount > 2000000 ? amount * 0.02 : 0": "60001", "amount - (amount > 2000000 ? amount * 0.02 : 0)": "2940025", "-1.5": "-2"} {
		if got, err := formula(expr, vars); err != nil || got != want {
			t.Errorf("%s got %s %v", expr, got, err)
		}
	}
	for _, expr := range []string{"missing", "amount / 0", "a.b", "call()", "amount ? 0"} {
		if _, err := formula(expr, vars); err == nil {
			t.Error(expr)
		}
	}
}
