package mail

import (
	"errors"
	"strings"
	"testing"
)

func TestConfigureFromEnv(t *testing.T) {
	cases := []struct {
		name                         string
		host, port, user, pass, from string
		enabled                      bool
		problem                      string
	}{
		{name: "semua kosong: email mati tanpa error"},
		{name: "port saja: email mati tanpa error", port: "587"},
		{name: "lengkap", host: "smtp.example.com", port: "465", user: "u", pass: "p", from: "Station Parfume <noreply@example.com>", enabled: true},
		{name: "port default 587, tanpa login", host: "localhost", from: "noreply@example.com", enabled: true},
		{name: "host kosong", from: "noreply@example.com", problem: "SMTP_HOST"},
		{name: "pengirim kosong", host: "smtp.example.com", problem: "SMTP_FROM"},
		{name: "pengirim bukan alamat", host: "smtp.example.com", from: "Station Parfume", problem: "SMTP_FROM"},
		{name: "username tanpa password", host: "smtp.example.com", user: "u", from: "noreply@example.com", problem: "SMTP_PASSWORD"},
		{name: "port salah", host: "smtp.example.com", port: "70000", from: "noreply@example.com", problem: "SMTP_PORT"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SMTP_HOST", c.host)
			t.Setenv("SMTP_PORT", c.port)
			t.Setenv("SMTP_USERNAME", c.user)
			t.Setenv("SMTP_PASSWORD", c.pass)
			t.Setenv("SMTP_FROM", c.from)
			err := ConfigureFromEnv()
			t.Cleanup(func() { Configure(nil) })
			if Enabled() != c.enabled {
				t.Errorf("Enabled() = %v, mau %v", Enabled(), c.enabled)
			}
			switch {
			case c.problem == "" && err != nil:
				t.Errorf("error tidak terduga: %v", err)
			case c.problem != "" && (!errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), c.problem)):
				t.Errorf("error = %v, mau menyebut %s", err, c.problem)
			}
			if err != nil && c.pass != "" && strings.Contains(err.Error(), c.pass) {
				t.Errorf("error memuat password SMTP")
			}
		})
	}
	t.Run("port tanpa isian", func(t *testing.T) {
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_PORT", "")
		t.Setenv("SMTP_USERNAME", "")
		t.Setenv("SMTP_PASSWORD", "")
		t.Setenv("SMTP_FROM", "noreply@example.com")
		if err := ConfigureFromEnv(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { Configure(nil) })
		if current.Port != 587 {
			t.Errorf("port = %d, mau 587", current.Port)
		}
	})
}

func TestSenderName(t *testing.T) {
	for value, want := range map[string]string{
		"noreply@example.com":                `"Station Parfume" <noreply@example.com>`,
		"Toko Lain <noreply@example.com>":    `"Toko Lain" <noreply@example.com>`,
		"Station Parfume <halo@example.com>": `"Station Parfume" <halo@example.com>`,
	} {
		from, err := sender(value)
		if err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		if from.String() != want {
			t.Errorf("%q → %s, mau %s", value, from.String(), want)
		}
	}
}

func TestSendRefusesNewLines(t *testing.T) {
	Configure(&Settings{Host: "127.0.0.1", Port: 1, From: "noreply@example.com"})
	t.Cleanup(func() { Configure(nil) })
	for _, c := range [][2]string{{"a@example.com\r\nBcc: b@example.com", "Halo"}, {"a@example.com", "Halo\nBcc: b@example.com"}} {
		if err := Send(c[0], c[1], "isi"); err == nil || !strings.Contains(err.Error(), "baris baru") {
			t.Errorf("Send(%q, %q) = %v, mau ditolak", c[0], c[1], err)
		}
	}
	Configure(nil)
	if err := Send("a@example.com", "Halo", "isi"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("tanpa pengaturan: %v", err)
	}
}
