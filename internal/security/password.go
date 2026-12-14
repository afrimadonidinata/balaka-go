package security

import (
	"strings"
	"unicode/utf16"
)

type PasswordErrors []string

func (e PasswordErrors) Message() string { return strings.Join(e, ". ") }
func (e PasswordErrors) Valid() bool     { return len(e) == 0 }

// ValidatePassword handles absent and empty submissions identically.
func ValidatePassword(password string) PasswordErrors {
	if password == "" {
		return PasswordErrors{"Password wajib diisi"}
	}
	var errs PasswordErrors
	// Java String.length counts UTF-16 code units.
	if len(utf16.Encode([]rune(password))) < 12 {
		errs = append(errs, "Password minimal 12 karakter")
	}
	for _, rule := range []struct{ chars, label string }{
		{"ABCDEFGHIJKLMNOPQRSTUVWXYZ", "huruf besar"},
		{"abcdefghijklmnopqrstuvwxyz", "huruf kecil"},
		{"0123456789", "angka"},
		{"!@#$%^&*()_+-=[]{};':\"\\|,.<>/?", "karakter khusus (!@#$%^&* dll)"},
	} {
		if !strings.ContainsAny(password, rule.chars) {
			errs = append(errs, "Password harus mengandung minimal satu "+rule.label)
		}
	}
	return errs
}
