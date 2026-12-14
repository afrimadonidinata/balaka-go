package security

import (
	"strings"
	"testing"
)

func TestPasswordValidator(t *testing.T) {
	for _, p := range []string{"SecurePass123!", "MyPassword123!", "Abcdefgh1234@", "P@ssw0rd!2024", "Complex#Pass99", "Test123456789$", "Abcdefgh12!@", strings.Repeat("A", 50) + strings.Repeat("a", 50) + "1!", "ValidPass123!"} {
		if e := ValidatePassword(p); !e.Valid() || e.Message() != "" {
			t.Errorf("unexpected errors: %v", e)
		}
	}
	for _, special := range "!@#$%^&*()_+-=[]{};':\"\\|,.<>/?" {
		if !ValidatePassword("SecurePass1" + string(special)).Valid() {
			t.Errorf("rejected %c", special)
		}
	}
	for _, c := range []struct{ password, reason string }{
		{"", "Password wajib diisi"}, {"Short1!aB", "minimal 12 karakter"},
		{"lowercase1234!", "huruf besar"}, {"UPPERCASE1234!", "huruf kecil"},
		{"NoDigitsHere!!", "angka"}, {"NoSpecialChar1", "karakter khusus"},
	} {
		e := ValidatePassword(c.password)
		if e.Valid() || len(e) != 1 || !strings.Contains(e.Message(), c.reason) {
			t.Errorf("expected %q, got %v", c.reason, e)
		}
	}
	e := ValidatePassword("short")
	if e.Valid() || len(e) != 4 {
		t.Errorf("expected four errors, got %v", e)
	}
	for _, part := range []string{"12 karakter", "huruf besar", "angka", "karakter khusus"} {
		if !strings.Contains(e.Message(), part) {
			t.Errorf("missing %q", part)
		}
	}
	if !strings.Contains(ValidatePassword("abc").Message(), ". ") {
		t.Error("missing separator")
	}
}
