package main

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

// Never derive reset links from the request Host header.
func resetSender() (func(string, string) error, error) {
	if os.Getenv("APP_PASSWORD_RESET_ENABLED") != "true" {
		return nil, nil
	}
	base := strings.TrimRight(os.Getenv("APP_BASE_URL"), "/")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("APP_BASE_URL must be a trusted HTTPS base URL")
	}
	from := os.Getenv("APP_PASSWORD_RESET_FROM")
	if a, err := mail.ParseAddress(from); err != nil || a.Address != from {
		return nil, errors.New("invalid APP_PASSWORD_RESET_FROM")
	}
	host, port := os.Getenv("SPRING_MAIL_HOST"), os.Getenv("SPRING_MAIL_PORT")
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
		if err = client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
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
