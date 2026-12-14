package web

import "testing"

func TestMailDevIsolation(t *testing.T) {
	t.Setenv("APP_PASSWORD_RESET_ENABLED", "true")
	t.Setenv("APP_PROFILE", "dev")
	t.Setenv("APP_MAILDEV", "true")
	t.Setenv("APP_BASE_URL", "http://127.0.0.1:10000")
	t.Setenv("APP_PASSWORD_RESET_FROM", "reset@example.test")
	t.Setenv("SPRING_MAIL_HOST", "127.0.0.1")
	t.Setenv("APP_SMTP_AUTH", "false")
	if send, err := ResetSender(); err != nil || send == nil {
		t.Fatal("local configuration", err)
	}
	for _, tc := range []struct{ key, value string }{
		{"APP_PROFILE", "production"}, {"APP_PROFILE", ""}, {"APP_MAILDEV", "false"},
		{"APP_BASE_URL", "https://example.test"}, {"APP_BASE_URL", "http://127.0.0.1@other.example"},
		{"SPRING_MAIL_HOST", "smtp.example.test"}, {"APP_SMTP_AUTH", "true"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if send, err := ResetSender(); err == nil || send != nil {
				t.Fatal("accepted unsafe MailDev configuration")
			}
		})
	}
	t.Setenv("APP_PROFILE", "production")
	t.Setenv("APP_MAILDEV", "false")
	t.Setenv("APP_BASE_URL", "https://example.test")
	t.Setenv("APP_SMTP_AUTH", "true")
	t.Setenv("SPRING_MAIL_USERNAME", "")
	t.Setenv("SPRING_MAIL_PASSWORD", "")
	if _, err := ResetSender(); err == nil {
		t.Fatal("missing production credentials accepted")
	}
	t.Setenv("APP_PASSWORD_RESET_ENABLED", "false")
	if send, err := ResetSender(); err != nil || send != nil {
		t.Fatal("expected disabled delivery")
	}
}
