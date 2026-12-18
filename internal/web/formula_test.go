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

func TestFormulaBranchesAndRounding(t *testing.T) {
	vars := map[string]string{"amount": "10.50", "amount + 1": "99", "42": "99"}
	for expr, want := range map[string]string{
		"amount": "10.50", "(amount)": "11", "amount + 1": "12", "42": "42",
		"amount > 10 ? (amount + 1) * 2 : missing":      "23",
		"amount < 10 ? 1 / 0 : amount > 9 ? 1 : 2":      "1",
		"(amount > 10 ? 1 : 0) + (amount < 20 ? 2 : 0)": "3",
		"amount * 2 + 3 / 2":                            "23", "-10.5": "-11", "1 / 3 * 3": "1",
	} {
		if got, err := formula(expr, vars); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", expr, got, err, want)
		}
	}
	for _, expr := range []string{"amount > 10 ? 1 : call()", "amount < 10 ? 1 + : 2", "amount > 10 ? 1 : 2 : 3", "amount * (1 + 2", "amount // comment"} {
		if validateFormula(expr) == nil {
			t.Errorf("accepted %q", expr)
		}
	}
	if previewFormula("amount / 0", "10") != nil {
		t.Fatal("preview accepted division by zero")
	}
}
