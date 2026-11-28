// Package mail sends the verification and password-reset emails. It speaks
// SMTP to Brevo (smtp-relay.brevo.com:587, STARTTLS), the relay the Node
// server used through nodemailer.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	netmail "net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Message is one email. DevSummary is what the dev logger prints instead of
// sending (for example "OTP 123456"); it is never sent anywhere.
type Message struct {
	To         string
	Subject    string
	HTML       string
	DevSummary string
}

// Sender delivers messages.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// ErrNotConfigured is returned when no SMTP credentials are set and the dev
// logger is not enabled.
var ErrNotConfigured = errors.New("email is not configured (set SMPT_USER, SMPT_PASSWORD and SENDER_EMAIL)")

// SMTPConfig holds the relay settings.
type SMTPConfig struct {
	Host, User, Password, From string
	Port                       int
}

// New picks the sender: SMTP when credentials exist, otherwise the dev
// logger when devLog is true (never in production; config refuses it),
// otherwise a sender that always fails with ErrNotConfigured.
func New(cfg SMTPConfig, devLog bool, log *slog.Logger) Sender {
	if cfg.User != "" && cfg.Password != "" && cfg.From != "" {
		return &smtpSender{cfg: cfg}
	}
	if devLog {
		log.Warn("DEV_LOG_EMAIL_CODES is on: emails are not sent, their codes and links are written to this log")
		return &devLogger{log: log}
	}
	return unconfigured{}
}

type unconfigured struct{}

func (unconfigured) Send(context.Context, Message) error { return ErrNotConfigured }

// Available reports whether s can deliver email (SMTP or the dev logger).
// Without it there is no way to verify an address or reset a password.
func Available(s Sender) bool {
	_, off := s.(unconfigured)
	return s != nil && !off
}

type devLogger struct{ log *slog.Logger }

func (d *devLogger) Send(_ context.Context, m Message) error {
	d.log.Warn("DEV_LOG_EMAIL_CODES: email not sent", "to", m.To, "subject", m.Subject, "dev_summary", m.DevSummary)
	return nil
}

type smtpSender struct{ cfg SMTPConfig }

func (s *smtpSender) Send(ctx context.Context, m Message) error {
	addr := net.JoinHostPort(s.cfg.Host, fmt.Sprint(s.cfg.Port))
	dialer := net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl) //nolint:errcheck
	} else {
		conn.SetDeadline(time.Now().Add(30 * time.Second)) //nolint:errcheck
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp client: %w", err)
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if err := c.Auth(smtp.PlainAuth("", s.cfg.User, s.cfg.Password, s.cfg.Host)); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err := c.Mail(s.cfg.From); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(buildMessage(s.cfg.From, m)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func buildMessage(from string, m Message) []byte {
	id := make([]byte, 12)
	rand.Read(id) //nolint:errcheck
	domain := "oneprompt.local"
	if i := strings.LastIndex(from, "@"); i >= 0 {
		domain = from[i+1:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", (&netmail.Address{Name: "One Prompt", Address: from}).String())
	fmt.Fprintf(&b, "To: %s\r\n", m.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", m.Subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", hex.EncodeToString(id), domain)
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.HTML, "\n", "\r\n"))
	return []byte(b.String())
}

// OTPMessage is the verification email (same template as utils/mailOption.ts).
func OTPMessage(to, code string) Message {
	return Message{
		To:         to,
		Subject:    "🔐 Your OTP Code - Verify Your Email",
		HTML:       fmt.Sprintf(otpTemplate, code, time.Now().Year()),
		DevSummary: "verification code " + code,
	}
}

// ResetMessage is the password-reset email.
func ResetMessage(to, link string) Message {
	return Message{
		To:         to,
		Subject:    "Reset your One Prompt password",
		HTML:       fmt.Sprintf(resetTemplate, link, link, time.Now().Year()),
		DevSummary: "password reset link " + link,
	}
}

const otpTemplate = `
  <div style="font-family: 'Segoe UI', Tahoma, Geneva, Verdana, sans-serif; background-color: #f7f9fc; padding: 40px 0;">
    <div style="max-width: 500px; margin: auto; background: white; border-radius: 12px; overflow: hidden; box-shadow: 0 6px 20px rgba(0,0,0,0.1);">
      <div style="background: linear-gradient(135deg, #4f46e5, #3b82f6); padding: 20px; text-align: center; color: white;">
        <h1 style="margin: 0; font-size: 24px;">Email Verification</h1>
        <p style="margin: 5px 0 0; font-size: 14px; opacity: 0.9;">Secure your account with the OTP below</p>
      </div>
      <div style="padding: 30px; text-align: center;">
        <p style="font-size: 16px; color: #555; margin-bottom: 20px;">
          Hello,
          Use the following One-Time Password to complete your verification:
        </p>
        <div style="display: inline-block; background: #f3f4f6; padding: 15px 25px; border-radius: 8px; border: 1px dashed #3b82f6;">
          <span style="font-size: 28px; letter-spacing: 6px; font-weight: bold; color: #1e3a8a;">%s</span>
        </div>
        <p style="margin-top: 20px; font-size: 14px; color: #666;">
          Please do not share this code with anyone.
        </p>
      </div>
      <div style="background: #f9fafb; padding: 15px; text-align: center; font-size: 12px; color: #888;">
        If you didn’t request this, you can safely ignore this email.
        <br><br>
        © %d One Prompt. All rights reserved.
      </div>
    </div>
  </div>
`

const resetTemplate = `
  <div style="font-family: 'Segoe UI', Tahoma, Geneva, Verdana, sans-serif; background-color: #f7f9fc; padding: 40px 0;">
    <div style="max-width: 500px; margin: auto; background: white; border-radius: 12px; overflow: hidden; box-shadow: 0 6px 20px rgba(0,0,0,0.1);">
      <div style="background: linear-gradient(135deg, #4f46e5, #3b82f6); padding: 20px; text-align: center; color: white;">
        <h1 style="margin: 0; font-size: 24px;">Reset your password</h1>
      </div>
      <div style="padding: 30px; text-align: center;">
        <p style="font-size: 16px; color: #555; margin-bottom: 20px;">Click the button below to choose a new password. The link is valid for 1 hour.</p>
        <a href="%s" style="display: inline-block; background: #4f46e5; color: white; padding: 12px 24px; border-radius: 8px; text-decoration: none;">Reset password</a>
        <p style="margin-top: 20px; font-size: 12px; color: #666; word-break: break-all;">%s</p>
      </div>
      <div style="background: #f9fafb; padding: 15px; text-align: center; font-size: 12px; color: #888;">
        If you didn’t request this, you can safely ignore this email.
        <br><br>
        © %d One Prompt. All rights reserved.
      </div>
    </div>
  </div>
`
