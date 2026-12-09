//go:build integration

package integration

import (
	"backend/src/config"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAccounts(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	ownerID := scalar[uint](t, "select id from users where email = ?", ownerEmail)
	list := func(token, query string) resp { return call(t, "GET", "/api/v1/users"+query, token, nil) }
	emails := func(r resp) string {
		var out []string
		for _, item := range r.List() {
			out = append(out, item.(map[string]any)["email"].(string))
		}
		return strings.Join(out, ",")
	}
	userPath := func(id uint) string { return fmt.Sprintf("/api/v1/users/%d", id) }
	setPassword := func(token string, id uint, password string) resp {
		return call(t, "PUT", userPath(id)+"/password", token, map[string]any{"password": password})
	}

	r := call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "  Admin Toko ", "email": "Admin@Test.local", "password": ownerPassword, "role": "admin"})
	d := r.Data()
	check(t, "owner membuat admin: nama dirapikan, email huruf kecil, belum punya pesanan", r.Status == 201 && d["name"] == "Admin Toko" &&
		d["email"] == "admin@test.local" && d["role"] == "admin" && num(d["order_count"]) == 0 && num(d["open_order_count"]) == 0 && d["created_at"] != nil, r.Status, string(r.Raw))
	adminID := uint(num(d["id"]))
	r = call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "Kembar", "email": "ADMIN@test.local", "password": ownerPassword, "role": "admin"})
	check(t, "email yang sudah dipakai → 409", r.Status == 409 && r.Message() == "Email sudah terdaftar", r.Status, string(r.Raw))
	r = call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "Panjang", "email": "panjang@test.local", "password": strings.Repeat("a", 73), "role": "admin"})
	check(t, "kata sandi 73 karakter → 400", r.Status == 400, r.Status, string(r.Raw))
	check(t, "nama hanya spasi → 400", call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "   ", "email": "spasi@test.local", "password": ownerPassword}).Status == 400)
	admin, adminRefresh := login(t, "/api/v1/auth/login/admin", "admin@test.local", ownerPassword)

	registerBuyer(t, "budi@test.local")
	budi, budiRefresh := login(t, "/api/v1/auth/login", "budi@test.local", buyerPassword)
	siti := registerBuyer(t, "siti@test.local")
	must(config.DB.Exec("update users set name = 'Siti Aminah' where email = 'siti@test.local'").Error)
	budiID := scalar[uint](t, "select id from users where email = 'budi@test.local'")
	sitiID := scalar[uint](t, "select id from users where email = 'siti@test.local'")

	check(t, "owner tanpa filter: semua akun, terbaru dulu", emails(list(owner, "")) == "siti@test.local,budi@test.local,admin@test.local,"+ownerEmail, emails(list(owner, "")))
	check(t, "role=user: pembeli saja", emails(list(owner, "?role=user")) == "siti@test.local,budi@test.local")
	check(t, "role=owner,admin: staf saja", emails(list(owner, "?role=owner,admin,warehouse,cs")) == "admin@test.local,"+ownerEmail)
	check(t, "role tidak dikenal → 400", list(owner, "?role=superadmin").Status == 400)
	check(t, "admin tanpa filter: pembeli saja", emails(list(admin, "")) == "siti@test.local,budi@test.local", emails(list(admin, "")))
	check(t, "admin meminta daftar staf → 403", list(admin, "?role=admin").Status == 403 && list(admin, "?role=user,owner").Status == 403)
	check(t, "cari nama, huruf besar-kecil bebas", emails(list(admin, "?role=user&q=SITI")) == "siti@test.local")
	check(t, "cari potongan email", emails(list(admin, "?q="+url.QueryEscape("budi@"))) == "budi@test.local")
	r = list(admin, "?q=tidak-ada")
	check(t, "tidak ada yang cocok → 200 dengan daftar kosong", r.Status == 200 && r.Body["data"] != nil && len(r.List()) == 0, r.Status, string(r.Raw))
	check(t, "limit dan offset", emails(list(owner, "?role=user&limit=1")) == "siti@test.local" && emails(list(owner, "?role=user&limit=1&offset=1")) == "budi@test.local")
	check(t, "admin membuka akun staf → 403, akun pembeli → 200",
		call(t, "GET", userPath(adminID), admin, nil).Status == 403 && call(t, "GET", userPath(ownerID), admin, nil).Status == 403 &&
			call(t, "GET", userPath(budiID), admin, nil).Status == 200)
	check(t, "owner membuka akun owner → 200", call(t, "GET", userPath(ownerID), owner, nil).Status == 200)
	check(t, "akun yang tidak ada → 404", call(t, "GET", userPath(9999), owner, nil).Status == 404 && call(t, "GET", "/api/v1/users/abc", owner, nil).Status == 404)

	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
	addToBag := func(token string) {
		t.Helper()
		if r := call(t, "POST", "/api/v1/cart/items", token, map[string]any{"variant_id": lav, "quantity": 1}); r.Status != 200 {
			t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
		}
	}
	addToBag(budi)
	r = call(t, "POST", "/api/v1/orders", budi, map[string]any{"delivery_method": "pickup", "recipient_name": "Budi Santoso", "recipient_phone": "081234567890"})
	check(t, "budi memesan", r.Status == 201, r.Status, string(r.Raw))
	d = call(t, "GET", userPath(budiID), admin, nil).Data()
	check(t, "detail akun menghitung pesanan dan yang belum selesai", num(d["order_count"]) == 1 && num(d["open_order_count"]) == 1, d)
	must(config.DB.Exec("update orders set status = 'COMPLETED', paid_at = now(), completed_at = now() where user_id = ?", budiID).Error)
	d = list(admin, "?q=budi").List()[0].(map[string]any)
	check(t, "pesanan selesai tidak dihitung sebagai belum selesai", num(d["order_count"]) == 1 && num(d["open_order_count"]) == 0, d)

	check(t, "admin tidak bisa memasang kata sandi owner atau admin",
		setPassword(admin, ownerID, "sandi-baru-123").Status == 403 && setPassword(admin, adminID, "sandi-baru-123").Status == 403)
	check(t, "owner tidak bisa memasang kata sandi akun owner", setPassword(owner, ownerID, "sandi-baru-123").Status == 403)
	check(t, "kata sandi terlalu pendek atau terlalu panjang → 400",
		setPassword(admin, budiID, "pendek").Status == 400 && setPassword(admin, budiID, strings.Repeat("a", 73)).Status == 400)
	check(t, "akun yang tidak ada → 404", setPassword(admin, 9999, "sandi-baru-123").Status == 404)
	check(t, "sebelum diganti: token budi dipakai", call(t, "GET", "/api/v1/cart", budi, nil).Status == 200)
	r = setPassword(admin, budiID, "sandi-baru-123")
	check(t, "admin memasang kata sandi baru untuk pembeli → 200", r.Status == 200, r.Status, string(r.Raw))
	check(t, "access token lama budi → 401", call(t, "GET", "/api/v1/cart", budi, nil).Status == 401)
	check(t, "refresh token lama budi → 401", call(t, "POST", "/api/v1/auth/refresh", budiRefresh, nil).Status == 401)
	check(t, "kata sandi lama → 401", call(t, "POST", "/api/v1/auth/login", "", map[string]any{"email": "budi@test.local", "password": buyerPassword}).Status == 401)
	check(t, "sesi akun lain tidak terganggu", call(t, "GET", "/api/v1/cart", siti, nil).Status == 200 && call(t, "GET", "/api/v1/users?role=user", admin, nil).Status == 200)
	time.Sleep(1100 * time.Millisecond)
	budi, budiRefresh = login(t, "/api/v1/auth/login", "budi@test.local", "sandi-baru-123")
	check(t, "masuk dengan kata sandi baru, tokennya dipakai", call(t, "GET", "/api/v1/cart", budi, nil).Status == 200)

	r = call(t, "GET", "/api/v1/auth/google", "", nil)
	loc, _ := url.Parse(r.Header.Get("Location"))
	state := loc.Query().Get("state")
	r = call(t, "GET", "/api/v1/auth/google/callback?code=good&state="+url.QueryEscape(state), "", nil, "Cookie", "oauth_state="+state)
	loc, _ = url.Parse(r.Header.Get("Location"))
	frag, _ := url.ParseQuery(loc.Fragment)
	googleToken := frag.Get("access_token")
	googleID := scalar[uint](t, "select id from users where provider_sub = 'g-123'")
	r = setPassword(admin, googleID, "sandi-baru-123")
	check(t, "akun Google tidak memakai kata sandi → 400", r.Status == 400 && strings.Contains(r.Message(), "Google"), r.Status, string(r.Raw))

	r = setPassword(owner, adminID, "sandi-admin-456")
	check(t, "owner memasang kata sandi baru untuk admin → 200, sesi lama admin berakhir", r.Status == 200 &&
		call(t, "GET", "/api/v1/admin/products", admin, nil).Status == 401 && call(t, "POST", "/api/v1/auth/refresh", adminRefresh, nil).Status == 401, r.Status)
	time.Sleep(1100 * time.Millisecond)
	admin, _ = login(t, "/api/v1/auth/login/admin", "admin@test.local", "sandi-admin-456")

	sitiBody := map[string]any{"name": "Siti Aminah", "email": "siti@test.local", "password": buyerPassword}
	r = call(t, "PUT", userPath(sitiID), admin, sitiBody)
	check(t, "PUT dengan kata sandi yang sama: sesi tetap", r.Status == 200 && num(r.Data()["order_count"]) == 0 && call(t, "GET", "/api/v1/cart", siti, nil).Status == 200, r.Status, string(r.Raw))
	check(t, "PUT ke email akun lain → 409", call(t, "PUT", userPath(sitiID), admin, with(sitiBody, "email", "budi@test.local")).Status == 409)
	r = call(t, "PUT", userPath(sitiID), admin, with(sitiBody, "password", "sandi-siti-789"))
	check(t, "PUT dengan kata sandi baru: sesi lama berakhir", r.Status == 200 && call(t, "GET", "/api/v1/cart", siti, nil).Status == 401, r.Status)

	addToBag(budi)
	check(t, "admin tidak bisa menghapus staf atau owner", call(t, "DELETE", userPath(adminID), admin, nil).Status == 403 && call(t, "DELETE", userPath(ownerID), admin, nil).Status == 403)
	check(t, "owner tidak bisa menghapus akun owner", call(t, "DELETE", userPath(ownerID), owner, nil).Status == 403)
	r = call(t, "DELETE", userPath(budiID), admin, nil)
	check(t, "admin menghapus pembeli → 200", r.Status == 200, r.Status, string(r.Raw))
	type erased struct {
		Name, Email, PasswordHash string
		Phone, PictureURL, Sub    *string
		Deleted                   bool
	}
	var row erased
	must(config.DB.Raw(`select name, email, password_hash, phone, picture_url, provider_sub as sub, deleted_at is not null as deleted
		from users where id = ?`, budiID).Scan(&row).Error)
	check(t, "data pembeli dikosongkan di barisnya", row.Name == "Akun dihapus" && row.Email == "" && row.PasswordHash == "-" &&
		row.Phone == nil && row.PictureURL == nil && row.Sub == nil && row.Deleted, row)
	check(t, "tasnya ikut dihapus, pesanannya tetap", scalar[int](t, "select count(*) from carts where user_id = ?", budiID) == 0 &&
		scalar[int](t, "select count(*) from orders where user_id = ?", budiID) == 1)
	check(t, "token budi → 401, refresh → 401, masuk → 401", call(t, "GET", "/api/v1/cart", budi, nil).Status == 401 &&
		call(t, "POST", "/api/v1/auth/refresh", budiRefresh, nil).Status == 401 &&
		call(t, "POST", "/api/v1/auth/login", "", map[string]any{"email": "budi@test.local", "password": "sandi-baru-123"}).Status == 401)
	check(t, "akun yang dihapus hilang dari daftar dan detail", emails(list(admin, "?role=user")) == "budi@gmail.com,siti@test.local" &&
		call(t, "GET", userPath(budiID), admin, nil).Status == 404 && call(t, "DELETE", userPath(budiID), admin, nil).Status == 404, emails(list(admin, "?role=user")))
	r = call(t, "GET", "/api/v1/admin/orders?q="+url.QueryEscape("Budi Santoso"), admin, nil)
	orders := asList(r.Data()["orders"])
	check(t, "pesanannya tetap terlihat staf, akun pembelinya tertulis dihapus", r.Status == 200 && len(orders) == 1 &&
		j(orders[0].(map[string]any)["buyer"]) == fmt.Sprintf(`{"email":"","id":%d,"name":"Akun dihapus"}`, budiID) &&
		orders[0].(map[string]any)["recipient_name"] == "Budi Santoso", r.Status, j(orders))
	check(t, "email lamanya tidak lagi menemukan pesanan itu", num(call(t, "GET", "/api/v1/admin/orders?q="+url.QueryEscape("budi@test.local"), admin, nil).Data()["total"]) == 0)
	r = call(t, "POST", "/api/v1/auth/register", "", map[string]any{"name": "Budi Baru", "email": "budi@test.local", "password": buyerPassword})
	check(t, "email itu bisa mendaftar lagi sebagai akun baru", r.Status == 201 && scalar[uint](t, "select id from users where email = 'budi@test.local' and deleted_at is null") != budiID, r.Status)
	baru, _ := login(t, "/api/v1/auth/login", "budi@test.local", buyerPassword)
	check(t, "akun baru tidak membawa pesanan lama", len(call(t, "GET", "/api/v1/orders", baru, nil).List()) == 0)

	r = call(t, "DELETE", userPath(googleID), admin, nil)
	check(t, "pembeli kedua dihapus: email kosong tidak bentrok, tautan Google dilepas", r.Status == 200 &&
		scalar[int](t, "select count(*) from users where email = '' and deleted_at is not null") == 2 &&
		scalar[int](t, "select count(*) from users where provider_sub is not null") == 0 &&
		call(t, "GET", "/api/v1/cart", googleToken, nil).Status == 401, r.Status, string(r.Raw))

	r = call(t, "DELETE", userPath(adminID), owner, nil)
	check(t, "owner menghapus admin: akun ditutup, nama dan email tetap tersimpan, sesinya berakhir", r.Status == 200 &&
		scalar[int](t, "select count(*) from users where id = ? and name = 'Admin Toko' and email = 'admin@test.local' and deleted_at is not null", adminID) == 1 &&
		call(t, "GET", "/api/v1/users", admin, nil).Status == 401 &&
		call(t, "POST", "/api/v1/auth/login/admin", "", map[string]any{"email": "admin@test.local", "password": "sandi-admin-456"}).Status == 401, r.Status)
	r = call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "Admin Baru", "email": "admin@test.local", "password": ownerPassword, "role": "admin"})
	check(t, "email admin yang dihapus bisa dipakai akun baru", r.Status == 201, r.Status, string(r.Raw))
	check(t, "daftar staf sesudahnya", emails(list(owner, "?role=owner,admin,warehouse,cs")) == "admin@test.local,"+ownerEmail)
}
