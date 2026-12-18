package web

import "testing"

// Go maps null and empty Java formulas to the empty string.
func TestFormulaEvaluatorTest(t *testing.T) {
	for _, tc := range []struct {
		name, expr, amount string
		vars               map[string]string
		want               string
		err                error
	}{
		{"shouldReturnAmountForAmountFormula", "amount", "10000000", nil, "10000000", nil},
		{"shouldReturnAmountForNullFormula", "", "10000000", nil, "10000000", nil},
		{"shouldReturnAmountForBlankFormula", "  ", "10000000", nil, "10000000", nil},
		{"shouldHandleCaseInsensitiveAmount", "AMOUNT", "10000000", nil, "10000000", nil},
		{"shouldCalculatePpn11Percent", "amount * 0.11", "10000000", nil, "1100000", nil},
		{"shouldCalculatePph23TwoPercent", "amount * 0.02", "5000000", nil, "100000", nil},
		{"shouldCalculateGrossWithPpn", "amount * 1.11", "10000000", nil, "11100000", nil},
		{"shouldCalculateNetWithPpnAndPph23", "amount * 1.09", "10000000", nil, "10900000", nil},
		{"shouldCalculateAddition", "amount + 1000", "10000000", nil, "10001000", nil},
		{"shouldCalculateSubtraction", "amount - 320000", "8000000", nil, "7680000", nil},
		{"shouldReturnConstantValue", "1000000", "10000000", nil, "1000000", nil},
		{"shouldApplyPph23WhenAboveThreshold", "amount > 2000000 ? amount * 0.02 : 0", "5000000", nil, "100000", nil},
		{"shouldReturnZeroWhenBelowThreshold", "amount > 2000000 ? amount * 0.02 : 0", "1500000", nil, "0", nil},
		{"shouldCalculateNetPaymentWithConditionalPph23", "amount - (amount > 2000000 ? amount * 0.02 : 0)", "5000000", nil, "4900000", nil},
		{"shouldReturnFullAmountWhenBelowThreshold", "amount - (amount > 2000000 ? amount * 0.02 : 0)", "1500000", nil, "1500000", nil},
		{"shouldHandleZeroAmount", "amount * 0.11", "0", nil, "0", nil},
		{"shouldHandleLargeAmount", "amount * 0.11", "1000000000000", nil, "110000000000", nil},
		{"shouldRoundToWholeRupiah", "amount / 3", "10000.333", nil, "3333", nil},
		{"shouldThrowExceptionForInvalidSyntax", "amount * * 0.11", "10000000", nil, "", errFormulaSyntax},
		{"shouldThrowExceptionForUnknownVariable", "unknownVar * 0.11", "10000000", nil, "", errFormulaValue},
		{"shouldEvaluateGrossSalaryVariable", "grossSalary", "10000000", map[string]string{"grossSalary": "10000000", "companyBpjs": "500000", "netPay": "9000000", "totalBpjs": "800000", "pph21": "200000"}, "10000000", nil},
		{"shouldEvaluateCompanyBpjsKesehatan", "companyBpjs * 0.8", "10000000", map[string]string{"companyBpjs": "500000"}, "400000", nil},
		{"shouldEvaluateCompanyBpjsKetenagakerjaan", "companyBpjs * 0.2", "10000000", map[string]string{"companyBpjs": "500000"}, "100000", nil},
		{"shouldEvaluateNetPayVariable", "netPay", "10000000", map[string]string{"netPay": "9000000"}, "9000000", nil},
		{"shouldEvaluateTotalBpjsVariable", "totalBpjs", "10000000", map[string]string{"totalBpjs": "800000"}, "800000", nil},
		{"shouldEvaluatePph21Variable", "pph21", "10000000", map[string]string{"pph21": "200000"}, "200000", nil},
		{"shouldEvaluateFeeVariable", "fee", "10000000", map[string]string{"fee": "5000000"}, "5000000", nil},
		{"shouldCalculatePpnFromFee", "fee * 0.11", "10000000", map[string]string{"fee": "5000000"}, "550000", nil},
		{"shouldCalculateDppFromFee", "fee * 0.89", "10000000", map[string]string{"fee": "5000000"}, "4450000", nil},
		{"shouldEvaluateAdditionOfTwoVariables", "principal + interest", "10000000", map[string]string{"principal": "8000000", "interest": "1500000"}, "9500000", nil},
		{"shouldEvaluateAdditionOfThreeVariables", "principal + interest + adminFee", "10000000", map[string]string{"principal": "8000000", "interest": "1500000", "adminFee": "500000"}, "10000000", nil},
		{"shouldEvaluateSingleCustomVariable", "adminFee", "10000000", map[string]string{"adminFee": "500000"}, "500000", nil},
		{"shouldThrowExceptionWhenVariableNotProvided", "grossSalary", "10000000", nil, "", errFormulaValue},
		{"shouldThrowExceptionWhenVariableInExpressionNotProvided", "companyBpjs * 0.8", "10000000", nil, "", errFormulaValue},
		{"shouldThrowExceptionWhenOneVariableMissing", "principal + interest", "10000000", map[string]string{"principal": "8000000"}, "", errFormulaValue},
		{"shouldConvertIntegerResult", "amount + 50", "100", nil, "150", nil},
		{"shouldConvertDoubleResult", "amount * 0.5", "100", nil, "50", nil},
		{"shouldRoundResult", "amount / 3", "100", nil, "33", nil},
		{"shouldHandleUnderscorePrefix", "_myVar", "1000", map[string]string{"_myVar": "500"}, "500", nil},
		{"shouldHandleIdentifierWithDigits", "var1", "1000", map[string]string{"var1": "300"}, "300", nil},
		{"shouldNotTreatExpressionAsIdentifier", "amount + 0", "1000", nil, "1000", nil},
		{"shouldEvaluateAmountViaPropertyAccessor", "amount * 1", "7777", nil, "7777", nil},
		{"shouldThrowForNonExistentProperty", "nonExistent * 2", "1000", nil, "", errFormulaValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{"amount": tc.amount}
			for k, v := range tc.vars {
				vars[k] = v
			}
			got, err := formula(tc.expr, vars)
			if err != tc.err || got != tc.want {
				t.Fatalf("%q returned %q, %v; want %q, %v", tc.expr, got, err, tc.want, tc.err)
			}
		})
	}
	for _, tc := range []struct {
		name, expr string
		invalid    bool
	}{
		{"shouldReturnEmptyListForValidFormula", "amount * 0.11", false},
		{"shouldReturnEmptyListForNullFormula", "", false},
		{"shouldReturnEmptyListForAmountFormula", "amount", false},
		{"shouldReturnErrorsForInvalidSyntax", "amount * * 0.11", true},
		{"shouldAcceptUnknownVariableDuringValidation", "unknownVar * 0.11", false},
		{"shouldValidateConditionalExpressions", "amount > 2000000 ? amount * 0.02 : 0", false},
		{"shouldAcceptSimpleIdentifierGrossSalary", "grossSalary", false},
		{"shouldAcceptSimpleIdentifierFee", "fee", false},
		{"shouldAcceptSimpleIdentifierCompanyBpjs", "companyBpjs", false},
		{"shouldAcceptSimpleIdentifierNetPay", "netPay", false},
		{"shouldAcceptSimpleIdentifierTotalBpjs", "totalBpjs", false},
		{"shouldAcceptSimpleIdentifierPph21", "pph21", false},
		{"shouldAcceptVariableInExpression", "companyBpjs * 0.8", false},
		{"shouldAcceptMultipleVariablesInExpression", "principal + interest", false},
		{"shouldAcceptComplexExpressionWithMultipleVariables", "principal + interest + adminFee", false},
		{"shouldAcceptCamelCaseIdentifiers", "bpjsKesehatan", false},
		{"shouldReturnEmptyForBlankFormula", "   ", false},
		{"shouldAcceptUnderscoreIdentifier", "_var1", false},
		{"shouldReturnSyntaxErrorForUnclosedParens", "amount * (0.11", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want error
			if tc.invalid {
				want = errFormulaSyntax
			}
			if err := validateFormula(tc.expr); err != want {
				t.Fatalf("%q: %v, want %v", tc.expr, err, want)
			}
		})
	}
	t.Run("shouldRejectExpressionsOutsideArithmetic", func(t *testing.T) {
		for _, tc := range []struct{ expr, reason string }{
			{"T(java.lang.Runtime).getRuntime().exec('id')", "Unsupported expression: type reference is not allowed in formulas"},
			{"amount * 0 + new java.io.File('/tmp').length()", "Unsupported expression: constructor is not allowed in formulas"},
			{"@journalTemplateService.findAll().size()", "Unsupported expression: bean reference is not allowed in formulas"},
			{"amount.negate()", "Unsupported expression: method call is not allowed in formulas"},
			{"#root.amount * 2", "Unsupported expression: variable reference is not allowed in formulas"},
			{"amount = 5", "Unsupported expression: assignment is not allowed in formulas"},
		} {
			err := validateFormula(tc.expr)
			if err == nil || err.Error() != tc.reason {
				t.Errorf("%q: %v, want %s", tc.expr, err, tc.reason)
			}
			if _, err := formula(tc.expr, map[string]string{"amount": "1", tc.expr: "1"}); err == nil {
				t.Errorf("evaluated %q", tc.expr)
			}
		}
	})
	for _, tc := range []struct{ name, expr, amount, want string }{
		{"shouldPreviewFormulaWithSampleAmount", "amount * 0.11", "10000000", "1100000"},
		{"shouldReturnNullForInvalidFormula", "invalid ** formula", "10000000", ""},
		{"shouldPreviewWithNullFormula", "", "5000", "5000"},
		{"shouldPreviewWithBlankFormula", "  ", "5000", "5000"},
		{"shouldPreviewConstantValue", "42", "5000", "42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := previewFormula(tc.expr, tc.amount)
			if tc.want == "" {
				if v != nil {
					t.Fatalf("unexpected preview %s", *v)
				}
				return
			}
			if v == nil {
				t.Fatal("missing preview")
			}
			if *v != tc.want {
				t.Fatalf("got %s, want %s", *v, tc.want)
			}
		})
	}
}
