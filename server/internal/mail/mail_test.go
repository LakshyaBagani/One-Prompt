package mail

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestSenderSelection(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	if _, ok := New(SMTPConfig{Host: "h", Port: 587, User: "u", Password: "p", From: "f@x.io"}, true, log).(*smtpSender); !ok {
		t.Error("credentials present: SMTP must be used even with the dev flag")
	}
	if err := New(SMTPConfig{}, false, log).Send(context.Background(), OTPMessage("a@b.co", "123456")); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no credentials, no dev flag: want ErrNotConfigured, got %v", err)
	}
	dev := New(SMTPConfig{}, true, log)
	if err := dev.Send(context.Background(), OTPMessage("a@b.co", "123456")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "verification code 123456") {
		t.Errorf("dev log = %s", buf.String())
	}
	if !Available(dev) || !Available(New(SMTPConfig{User: "u", Password: "p", From: "f@x.io"}, false, log)) {
		t.Error("SMTP and the dev logger can deliver email")
	}
	if Available(New(SMTPConfig{}, false, log)) || Available(nil) {
		t.Error("no credentials and no dev flag: email is not available")
	}
}

func TestMessageFormat(t *testing.T) {
	m := OTPMessage("a@b.co", "654321")
	if !strings.Contains(m.HTML, "654321") {
		t.Fatal("code missing from email")
	}
	raw := string(buildMessage("noreply@oneprompt.io", m))
	for _, want := range []string{"From: \"One Prompt\" <noreply@oneprompt.io>", "To: a@b.co", "Content-Type: text/html; charset=UTF-8", "Subject: =?utf-8?"} {
		if !strings.Contains(raw, want) {
			t.Errorf("message lacks %q", want)
		}
	}
}
