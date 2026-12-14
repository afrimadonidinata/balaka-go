package web

import (
	"crypto/tls"
	"errors"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"
)

// ResetSender uses a configured origin independent of the request Host header.
func ResetSender() (func(string, string) error, error) {
	if os.Getenv("APP_PASSWORD_RESET_ENABLED") != "true" {
		return nil, nil
	}
	local := os.Getenv("APP_MAILDEV") == "true"
	if local && os.Getenv("APP_PROFILE") != "dev" && os.Getenv("APP_PROFILE") != "test" {
		return nil, errors.New("MailDev requires dev or test profile")
	}
	base := strings.TrimRight(os.Getenv("APP_BASE_URL"), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(base, "#") {
		return nil, errors.New("invalid APP_BASE_URL")
	}
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, errors.New("APP_BASE_URL requires HTTPS outside MailDev")
	}
	from := os.Getenv("APP_PASSWORD_RESET_FROM")
	if a, err := mail.ParseAddress(from); err != nil || a.Address != from {
		return nil, errors.New("invalid APP_PASSWORD_RESET_FROM")
	}
	host, port := os.Getenv("SPRING_MAIL_HOST"), os.Getenv("SPRING_MAIL_PORT")
	if local && (host != "127.0.0.1" || u.Hostname() != "127.0.0.1" || os.Getenv("APP_SMTP_AUTH") != "false") {
		return nil, errors.New("MailDev requires loopback SMTP, loopback base URL and APP_SMTP_AUTH=false")
	}
	if local && port == "" {
		port = "1025"
	}
	if host == "" {
		return nil, errors.New("missing SPRING_MAIL_HOST")
	}
	if port == "" {
		port = "587"
	}
	user, pass := os.Getenv("SPRING_MAIL_USERNAME"), os.Getenv("SPRING_MAIL_PASSWORD")
	auth := os.Getenv("APP_SMTP_AUTH") != "false"
	if auth && (user == "" || pass == "") {
		return nil, errors.New("missing SMTP credentials")
	}
	return func(address, token string) error {
		if a, err := mail.ParseAddress(address); err != nil || a.Address != address {
			return errors.New("invalid recipient")
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 5*time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return err
		}
		client, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		defer client.Close()
		if !local {
			if err = client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				return err
			}
		}
		if auth {
			if err = client.Auth(smtp.PlainAuth("", user, pass, host)); err != nil {
				return err
			}
		}
		if err = client.Mail(from); err != nil {
			return err
		}
		if err = client.Rcpt(address); err != nil {
			return err
		}
		msg, err := client.Data()
		if err != nil {
			return err
		}
		_, err = msg.Write([]byte("From: " + from + "\r\nTo: " + address + "\r\nSubject: Balaka - Reset password\r\n\r\nTautan berlaku selama 30 menit.\r\n" + base + "/reset-password?token=" + url.QueryEscape(token) + "\r\n"))
		if err != nil {
			return err
		}
		return msg.Close()
	}, nil
}
