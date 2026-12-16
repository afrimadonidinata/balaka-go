package security

import "strings"

// These display masks preserve short values to match the Java UI.
// Use MaskID for employee exports, including encrypted identifiers.
func MaskNIK(v *string) *string         { return MaskMiddle(v, 4, 4) }
func MaskNPWP(v *string) *string        { return MaskMiddle(v, 4, 3) }
func MaskBankAccount(v *string) *string { return MaskMiddle(v, 3, 3) }
func MaskBPJS(v *string) *string        { return MaskMiddle(v, 3, 3) }
func MaskPhone(v *string) *string       { return MaskMiddle(v, 4, 3) }

func MaskEmail(v *string) *string {
	if v == nil {
		return nil
	}
	local, domain, found := strings.Cut(*v, "@")
	if !found {
		return v
	}
	masked := *MaskMiddle(&local, 2, 0) + "@" + domain
	return &masked
}

func MaskMiddle(v *string, first, last int) *string {
	if v == nil {
		return nil
	}
	chars := []rune(*v)
	if first < 0 || last < 0 {
		first, last = 0, 0
	}
	if first >= len(chars) || last >= len(chars)-first {
		return v
	}
	for i := first; i < len(chars)-last; i++ {
		chars[i] = '*'
	}
	masked := string(chars)
	return &masked
}
