package security

import "testing"

func TestDisplayMasks(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mask      func(*string) *string
		unchanged []string
		examples  map[string]string
	}{
		{"NIK", MaskNIK, []string{"1234567", "12345", "", "12345678"}, map[string]string{"3201234567890001": "3201********0001", "123456789": "1234*6789"}},
		{"NPWP", MaskNPWP, []string{"1234567", ""}, map[string]string{"12.345.678.9-012.345": "12.3*************345", "123456789012345": "1234********345"}},
		{"bank", MaskBankAccount, []string{"12345", "1234", "", "123456"}, map[string]string{"1234567890": "123****890", "123456789012345": "123*********345", "1234567": "123*567"}},
		{"phone", MaskPhone, []string{"123456", "12345", "", "1234567"}, map[string]string{"081234567890": "0812*****890", "+6281234567890": "+628*******890", "12345678": "1234*678"}},
		{"BPJS", MaskBPJS, []string{"12345", "1234", "", "123456"}, map[string]string{"0001234567890": "000*******890"}},
		{"email", MaskEmail, []string{"ab@example.com", "a@example.com", "notanemail"}, map[string]string{"john.doe@example.com": "jo******@example.com", "abc@example.com": "ab*@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mask(nil) != nil {
				t.Error("null field changed")
			}
			for _, v := range tc.unchanged {
				tc.examples[v] = v
			}
			for input, want := range tc.examples {
				original := input
				if got := tc.mask(&input); got == nil || *got != want || input != original {
					t.Errorf("incorrect mask for %q", original)
				}
			}
		})
	}
}
func TestMaskMiddle(t *testing.T) {
	if MaskMiddle(nil, 3, 3) != nil {
		t.Error("null field changed")
	}
	for _, tc := range []struct {
		input       string
		first, last int
		want        string
	}{
		{"1234567890", 3, 3, "123****890"}, {"abcdefghij", 2, 2, "ab******ij"}, {"test", 1, 1, "t**t"}, {"ab", 1, 1, "ab"},
		{"abcd", 2, 2, "abcd"}, {"abc", 2, 2, "abc"}, {"abcde", 2, 2, "ab*de"}, {"abcdef", 0, 0, "******"}, {"é🙂à", 1, 1, "é*à"},
	} {
		if got := MaskMiddle(&tc.input, tc.first, tc.last); got == nil || *got != tc.want {
			t.Errorf("incorrect mask for %q", tc.input)
		}
	}
}
