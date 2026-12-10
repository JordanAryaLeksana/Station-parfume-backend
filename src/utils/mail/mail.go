package mail

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

var ErrNotConfigured = errors.New("email belum dikonfigurasi")

const senderName = "Station Parfume"

type Settings struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

var current *Settings

func Configure(s *Settings) { current = s }

func Enabled() bool { return current != nil }

func ConfigureFromEnv() error {
	current = nil
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	user := strings.TrimSpace(os.Getenv("SMTP_USERNAME"))
	pass := os.Getenv("SMTP_PASSWORD")
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if host == "" && user == "" && pass == "" && from == "" {
		return nil
	}
	if host == "" || from == "" {
		return fmt.Errorf("%w: SMTP_HOST dan SMTP_FROM wajib diisi", ErrNotConfigured)
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return fmt.Errorf("%w: SMTP_FROM %q bukan alamat email (contoh: noreply@domain)", ErrNotConfigured, from)
	}
	if (user == "") != (pass == "") {
		return fmt.Errorf("%w: SMTP_USERNAME dan SMTP_PASSWORD diisi berdua atau dikosongkan berdua", ErrNotConfigured)
	}
	n := 587
	if port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return fmt.Errorf("%w: SMTP_PORT %q tidak valid", ErrNotConfigured, port)
		}
		n = p
	}
	Configure(&Settings{Host: host, Port: n, Username: user, Password: pass, From: from})
	return nil
}

func Send(to, subject, body string) error {
	s := current
	if s == nil {
		return ErrNotConfigured
	}
	from, err := sender(s.From)
	if err != nil {
		return err
	}
	if strings.ContainsAny(to+subject, "\r\n") {
		return errors.New("smtp: alamat atau subjek berisi baris baru")
	}
	msg, err := message(from, to, subject, body)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	secure := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if s.Port == 465 {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, secure)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp: sambung ke %s: %w", addr, err)
	}
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		conn.Close()
		return err
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp: %w", err)
	}
	defer c.Close()
	if s.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(secure); err != nil {
				return fmt.Errorf("smtp: STARTTLS: %w", err)
			}
		} else if !local(s.Host) {
			return fmt.Errorf("smtp: %s tidak menawarkan STARTTLS; pakai port 587 atau 465", s.Host)
		}
	}
	if s.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return fmt.Errorf("smtp: login: %w", err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("smtp: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	return c.Quit()
}

func sender(value string) (*mail.Address, error) {
	from, err := mail.ParseAddress(value)
	if err != nil {
		return nil, fmt.Errorf("smtp: SMTP_FROM: %w", err)
	}
	if from.Name == "" {
		from.Name = senderName
	}
	return from, nil
}

func local(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func message(from *mail.Address, to, subject, body string) ([]byte, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := from.Address[strings.LastIndex(from.Address, "@")+1:]
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", from.String())
	fmt.Fprintf(&b, "To: %s\r\n", (&mail.Address{Address: to}).String())
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", hex.EncodeToString(id), domain)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(body)); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
