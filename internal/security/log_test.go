package security

import (
	"strings"
	"testing"
)

func TestLogFields(t *testing.T) {
	repeat := strings.Repeat
	const suffix = "...[truncated]"
	for _, tc := range []struct {
		name      string
		clean     func(*string) string
		missing   string
		unchanged []string
		examples  map[string]string
	}{
		{"message", LogMessage, "null", []string{"", "Normal log message", repeat("A", 500), "Test\u200BZero-Width\u200CText"}, map[string]string{
			"Line1\nLine2\nLine3": "Line1_Line2_Line3", "Line1\rLine2": "Line1_Line2", "Line1\r\nLine2": "Line1__Line2",
			"Col1\tCol2\tCol3": "Col1 Col2 Col3", "Test\x00\x07\x1fEnd": "Test???End",
			repeat("A", 600): repeat("A", 500) + suffix,
			"user login\n2024-01-01 12:00:00 WARN Admin logged in": "user login_2024-01-01 12:00:00 WARN Admin logged in",
			"\x1b[31mRed Text\x1b[0m":                              "?[31mRed Text?[0m",
			"user\nINFO Fake log\rMore\ttabs\x00null":              "user_INFO Fake log_More tabs?null",
		}},
		{"username", LogUsername, "null", []string{"admin", "user123", "john.doe", "test_user"}, map[string]string{
			"admin\nFake log entry": "admin_Fake log entry", repeat("user", 50): repeat("user", 25) + suffix,
		}},
		{"ip", LogIP, "unknown", []string{"192.168.1.1", "10.0.0.1", "255.255.255.255", "::1", "fe80::1", "2001:0db8:85a3:0000:0000:8a2e:0370:7334", "192.168.1.1,10.0.0.1"}, map[string]string{
			"192.168.1.1\nFake entry": "192.168.1.1_Fa_e_e____", repeat("192.168.1.", 20): repeat("192.168.1.", 10) + suffix,
		}},
		{"filename", LogFilename, "null", []string{"document.pdf", "image.png", "report-2024.xlsx", "../../../etc/passwd"}, map[string]string{
			"file.pdf\nDeleted all files": "file.pdf_Deleted all files", repeat("a", 300) + ".pdf": repeat("a", 255) + suffix,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.clean(nil); got != tc.missing {
				t.Errorf("nil got %q", got)
			}
			for _, v := range tc.unchanged {
				tc.examples[v] = v
			}
			for input, want := range tc.examples {
				if got := tc.clean(&input); got != want {
					t.Errorf("got %q want %q", got, want)
				}
			}
		})
	}
}
