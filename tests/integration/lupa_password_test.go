//go:build integration

package integration

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"backend/src/config"
	"backend/src/repository"
	mailer "backend/src/utils/mail"
)

type sentMail struct {
	auth, from, to, data string
}

type fakeSMTP struct {
	addr   string
	mu     sync.Mutex
	sent   []sentMail
	notify chan struct{}
}

func startFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{addr: ln.Addr().String(), notify: make(chan struct{}, 100)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	reply := func(s string) { fmt.Fprintf(conn, "%s\r\n", s) }
	reply("220 fake ESMTP")
	var m sentMail
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			reply("250-fake")
			reply("250 AUTH PLAIN")
		case strings.HasPrefix(upper, "AUTH PLAIN "):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN "):]))
			m.auth = string(raw)
			reply("235 ok")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			m.from = strings.Trim(line[len("MAIL FROM:"):], "<> ")
			reply("250 ok")
		case strings.HasPrefix(upper, "RCPT TO:"):
			m.to = strings.Trim(line[len("RCPT TO:"):], "<> ")
			reply("250 ok")
		case upper == "DATA":
			reply("354 lanjut")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			m.data = b.String()
			f.mu.Lock()
			f.sent = append(f.sent, m)
			f.mu.Unlock()
			f.notify <- struct{}{}
			m = sentMail{auth: m.auth}
			reply("250 diterima")
		case upper == "QUIT":
			reply("221 sampai jumpa")
			return
		default:
			reply("250 ok")
		}
	}
}

func (f *fakeSMTP) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func (f *fakeSMTP) wait(t *testing.T) sentMail {
	t.Helper()
	select {
	case <-f.notify:
	case <-time.After(5 * time.Second):
		t.Fatal("email tidak datang dalam 5 detik")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[len(f.sent)-1]
}

var resetLink = regexp.MustCompile(`https://shop\.test/atur-password#token=([A-Za-z0-9_-]{43})`)

func readResetMail(t *testing.T, m sentMail) (subject, from, to, body, token string) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(m.data))
	if err != nil {
		t.Fatalf("email tidak terbaca: %v", err)
	}
	subject, _ = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	raw, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatalf("isi email tidak terbaca: %v", err)
	}
	body = string(raw)
	if found := resetLink.FindStringSubmatch(body); found != nil {
		token = found[1]
	}
	return subject, msg.Header.Get("From"), msg.Header.Get("To"), body, token
}

func clearKeys(t *testing.T, pattern string) {
	t.Helper()
	ctx := context.Background()
	keys, err := config.RedisClient.Keys(ctx, pattern).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) > 0 {
		if err := config.RedisClient.Del(ctx, keys...).Err(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPasswordReset(t *testing.T) {
	resetData(t)
	smtp := startFakeSMTP(t)
	mailer.Configure(nil)
	t.Cleanup(func() { mailer.Configure(nil) })
	forgot := func(email string) resp {
		return call(t, "POST", "/api/v1/auth/forgot-password", "", map[string]any{"email": email})
	}
	reset := func(token, password string) resp {
		return call(t, "POST", "/api/v1/auth/reset-password", "", map[string]any{"token": token, "password": password})
	}
	quiet := func(name string, want int) {
		t.Helper()
		time.Sleep(300 * time.Millisecond)
		check(t, name, smtp.count() == want, smtp.count())
	}

	r := call(t, "GET", "/api/v1/auth/forgot-password", "", nil)
	check(t, "tanpa SMTP: email mati", r.Status == 200 && r.Data()["enabled"] == false, r.Status, string(r.Raw))
	r = forgot("budi@test.local")
	check(t, "tanpa SMTP: kirim tautan 503", r.Status == 503, r.Status, string(r.Raw))

	host, port, _ := net.SplitHostPort(smtp.addr)
	n, _ := strconv.Atoi(port)
	mailer.Configure(&mailer.Settings{Host: host, Port: n, Username: "kirim", Password: "sandi-smtp", From: "Station Parfume <noreply@shop.test>"})
	r = call(t, "GET", "/api/v1/auth/forgot-password", "", nil)
	check(t, "dengan SMTP: email aktif", r.Status == 200 && r.Data()["enabled"] == true, r.Status, string(r.Raw))

	oldAccess := registerBuyer(t, "budi@test.local")
	budiID := scalar[uint](t, "SELECT id FROM users WHERE email = ?", "budi@test.local")
	sub := "google-sub-1"
	if err := config.DB.Create(&repository.User{Name: "Pakai Google", Email: "google@test.local", Provider: repository.ProviderGoogle,
		ProviderSub: &sub, Role: repository.RoleUser}).Error; err != nil {
		t.Fatal(err)
	}

	check(t, "email tidak valid → 400", forgot("bukan-email").Status == 400)
	for _, email := range []string{"tidak-ada@test.local", ownerEmail, "google@test.local"} {
		r = forgot(email)
		check(t, "jawaban sama untuk "+email, r.Status == 200 && r.Message() == "Reset Link Requested", r.Status, string(r.Raw))
	}
	quiet("akun tidak ada, staf, dan akun Google tidak dikirimi email", 0)

	clearKeys(t, "rl:forgot-password:*")
	r = forgot("  Budi@Test.Local ")
	check(t, "pembeli: 200", r.Status == 200, r.Status, string(r.Raw))
	m := smtp.wait(t)
	subject, from, to, body, token := readResetMail(t, m)
	check(t, "SMTP: login, pengirim, penerima", m.auth == "\x00kirim\x00sandi-smtp" && m.from == "noreply@shop.test" && m.to == "budi@test.local", fmt.Sprintf("%q %q %q", m.auth, m.from, m.to))
	check(t, "header email", subject == "Kata sandi baru untuk akun Station Parfume" && from == `"Station Parfume" <noreply@shop.test>` && to == "<budi@test.local>", subject, " | ", from, " | ", to)
	check(t, "isi email: sapaan, tautan, masa berlaku", strings.HasPrefix(body, "Halo Pembeli,") && token != "" && strings.Contains(body, "berlaku 30 menit"), body)

	r = forgot("budi@test.local")
	check(t, "minta lagi dalam 2 menit: 200", r.Status == 200)
	quiet("minta lagi dalam 2 menit: tidak ada email baru", 1)

	check(t, "token salah → 410", reset("bukan-token", "sandi-baru-123").Status == 410)
	r = reset(token, "pendek")
	check(t, "kata sandi terlalu pendek → 400", r.Status == 400, r.Status, string(r.Raw))
	r = reset(token, "sandi-baru-123")
	check(t, "token yang sama tetap berlaku setelah 400, kata sandi tersimpan", r.Status == 200 && r.Message() == "Password Reset", r.Status, string(r.Raw))
	check(t, "token sekali pakai → 410", reset(token, "sandi-lain-456").Status == 410)
	check(t, "sesi lama dicabut", call(t, "GET", "/api/v1/cart", oldAccess, nil).Status == 401)
	check(t, "kata sandi lama → 401", call(t, "POST", "/api/v1/auth/login", "", map[string]any{"email": "budi@test.local", "password": buyerPassword}).Status == 401)
	time.Sleep(1100 * time.Millisecond)
	access, _ := login(t, "/api/v1/auth/login", "budi@test.local", "sandi-baru-123")
	check(t, "masuk dengan kata sandi baru", call(t, "GET", "/api/v1/cart", access, nil).Status == 200)

	clearKeys(t, fmt.Sprintf("password-reset-wait:%d", budiID))
	forgot("budi@test.local")
	_, _, _, _, first := readResetMail(t, smtp.wait(t))
	clearKeys(t, fmt.Sprintf("password-reset-wait:%d", budiID))
	clearKeys(t, "rl:forgot-password:*")
	forgot("budi@test.local")
	_, _, _, _, second := readResetMail(t, smtp.wait(t))
	check(t, "dua tautan berbeda", first != "" && second != "" && first != second)
	check(t, "tautan lama tidak berlaku setelah ada yang baru", reset(first, "sandi-ketiga-789").Status == 410)
	check(t, "tautan terbaru berlaku", reset(second, "sandi-ketiga-789").Status == 200)

	clearKeys(t, "rl:forgot-password:*")
	for i := range 5 {
		check(t, fmt.Sprintf("permintaan ke-%d diterima", i+1), forgot(fmt.Sprintf("orang%d@test.local", i)).Status == 200)
	}
	r = forgot("orang6@test.local")
	check(t, "permintaan ke-6 dalam 15 menit → 429", r.Status == 429 && r.Header.Get("Retry-After") != "", r.Status)

	if err := config.DB.Delete(&repository.User{}, budiID).Error; err != nil {
		t.Fatal(err)
	}
	clearKeys(t, "rl:forgot-password:*")
	clearKeys(t, fmt.Sprintf("password-reset-wait:%d", budiID))
	sentBefore := smtp.count()
	check(t, "akun terhapus: jawaban sama", forgot("budi@test.local").Status == 200)
	quiet("akun terhapus tidak dikirimi email", sentBefore)
}
