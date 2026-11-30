//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"backend/migrations"
	"backend/src/config"
	"backend/src/modules/payment/doku"
	paymentservices "backend/src/modules/payment/services"
	notifypkg "backend/src/notify"
	"backend/src/repository"
)

type notifyRecorder struct {
	mu     sync.Mutex
	events []string
}

func (r *notifyRecorder) add(kind string, o repository.Order) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, kind+":"+o.OrderNo)
}

func (r *notifyRecorder) OrderPaid(o repository.Order)           { r.add("paid", o) }
func (r *notifyRecorder) OrderShipped(o repository.Order)        { r.add("shipped", o) }
func (r *notifyRecorder) OrderReadyForPickup(o repository.Order) { r.add("ready", o) }
func (r *notifyRecorder) OrderReturned(o repository.Order)       { r.add("returned", o) }

func (r *notifyRecorder) count(kind, orderNo string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.events {
		if e == kind+":"+orderNo {
			n++
		}
	}
	return n
}

func useRecorder(t *testing.T) *notifyRecorder {
	rec := &notifyRecorder{}
	notifypkg.Use(rec)
	t.Cleanup(func() { notifypkg.Use(notifypkg.LogNotifier{}) })
	return rec
}

func with(m map[string]any, kv ...any) map[string]any {
	c := maps.Clone(m)
	for i := 0; i+1 < len(kv); i += 2 {
		c[kv[i].(string)] = kv[i+1]
	}
	return c
}

func without(m map[string]any, keys ...string) map[string]any {
	c := maps.Clone(m)
	for _, k := range keys {
		delete(c, k)
	}
	return c
}

func courierBody(code, province, city string) map[string]any {
	return map[string]any{"delivery_method": "courier", "courier": code, "cod_terms_accepted": true,
		"recipient_name": "Pembeli", "recipient_phone": "081234567890", "province": province, "city": city,
		"district": "Kecamatan", "postal_code": "12345", "address": "Jl. Uji 1"}
}

func TestCheckoutDelivery(t *testing.T) {
	resetData(t)
	buyer := registerBuyer(t, "checkout@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
	addToBag := func(q int) {
		t.Helper()
		if r := call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": lav, "quantity": q}); r.Status != 200 {
			t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
		}
	}
	inBag := func() int {
		return scalar[int](t, `select coalesce(sum(ci.quantity), 0) from cart_items ci join carts c on c.id = ci.cart_id
			join users u on u.id = c.user_id where u.email = 'checkout@test.local'`)
	}
	orders := func() int { return scalar[int](t, "select count(*) from orders") }
	post := func(body map[string]any) resp { return call(t, "POST", "/api/v1/orders", buyer, body) }

	r := call(t, "GET", "/api/v1/shipping/options", "", nil)
	check(t, "pilihan kirim publik: 38 provinsi, 4 kurir", r.Status == 200 &&
		len(asList(r.Data()["provinces"])) == 38 && len(asList(r.Data()["options"])) == 4, r.Status, string(r.Raw))

	addToBag(1)
	bandung := courierBody("jne", "Jawa Barat", "Bandung")
	check(t, "J&T tanpa setuju COD → 400, tas tetap",
		post(with(courierBody("jnt", "Jawa Barat", "Bandung"), "cod_terms_accepted", false)).Status == 400 && inBag() == 1)
	check(t, "kirim tanpa alamat → 400", post(without(bandung, "address")).Status == 400)
	check(t, "kirim tanpa kurir → 400", post(without(bandung, "courier")).Status == 400)
	check(t, "kode pos bukan 5 angka → 400", post(with(bandung, "postal_code", "1234")).Status == 400)
	check(t, "provinsi tidak dikenal → 400", post(courierBody("jne", "Jakarta Raya", "Jakarta")).Status == 400)
	check(t, "Wahana ke Bandung → 400 (bukan wilayah gratis)", post(courierBody("wahana", "Jawa Barat", "Bandung")).Status == 400)
	check(t, "Diantar toko ke Bekasi → 400 (khusus Karawang)", post(courierBody("kurir_toko", "Jawa Barat", "Bekasi")).Status == 400)
	check(t, "kurir yang tidak dipakai toko → 400", post(courierBody("sicepat", "Jawa Barat", "Bandung")).Status == 400)
	check(t, "nomor WA bukan HP → 400", post(with(bandung, "recipient_phone", "021-555-1234")).Status == 400)
	check(t, "cara kirim tidak dikenal → 400", post(with(bandung, "delivery_method", "kapal")).Status == 400)
	r = post(with(bandung, "expected_total", 1))
	check(t, "total berubah → 409, tas tetap", r.Status == 409 && inBag() == 1, r.Status, string(r.Raw))
	check(t, "belum ada pesanan dari percobaan gagal", orders() == 0)

	r = post(map[string]any{"delivery_method": "pickup", "recipient_name": "Pembeli", "recipient_phone": "+62 812-3456-7890",
		"address": "diabaikan", "province": "Bali", "courier": "jnt"})
	d := r.Data()
	check(t, "ambil di toko tanpa alamat → 201, alamat & kurir dikosongkan", r.Status == 201 && d["delivery_method"] == "pickup" &&
		d["courier"] == nil && d["shipping_payment"] == nil && d["shipping_address"] == "" && d["shipping_province"] == "", r.Status, string(r.Raw))
	check(t, "nomor WA dinormalkan ke 08…", d["recipient_phone"] == "081234567890", d["recipient_phone"])
	check(t, "tas kosong setelah checkout", inBag() == 0)

	addToBag(1)
	r = post(courierBody("wahana", "Jawa Barat", "Kota Bekasi"))
	d = r.Data()
	check(t, "Wahana ke Bekasi → gratis ongkir, tanpa persetujuan COD", r.Status == 201 && d["courier"] == "wahana" &&
		d["shipping_payment"] == "free" && d["cod_agreed_at"] == nil, string(r.Raw))

	addToBag(1)
	r = post(courierBody("jnt", "Papua", "Jayapura"))
	d = r.Data()
	check(t, "J&T ke Papua → ongkir COD + waktu setuju tercatat", r.Status == 201 && d["courier"] == "jnt" &&
		d["shipping_payment"] == "cod" && d["cod_agreed_at"] != nil, string(r.Raw))

	addToBag(1)
	r = post(courierBody("kurir_toko", "jawa barat", "Kab. Karawang"))
	d = r.Data()
	check(t, "Diantar toko ke Karawang → gratis, nama provinsi dibakukan", r.Status == 201 && d["courier"] == "kurir_toko" &&
		d["shipping_payment"] == "free" && d["shipping_province"] == "Jawa Barat", string(r.Raw))

	addToBag(2)
	bag := call(t, "GET", "/api/v1/cart", buyer, nil)
	r = post(with(bandung, "expected_total", num(bag.Data()["total_price"])))
	check(t, "expected_total cocok → 201", r.Status == 201, r.Status, string(r.Raw))

	addToBag(1)
	before := orders()
	body, _ := json.Marshal(bandung)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, _ := http.NewRequest("POST", srv.URL+"/api/v1/orders", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+buyer)
			if res, err := http.DefaultClient.Do(req); err == nil {
				codes[i] = res.StatusCode
				res.Body.Close()
			}
		}(i)
	}
	wg.Wait()
	slices.Sort(codes)
	check(t, "checkout bersamaan → tepat satu pesanan", slices.Equal(codes, []int{201, 400}) && orders() == before+1, codes)
}

func exec(t *testing.T, q string, args ...any) error {
	t.Helper()
	return config.DB.Exec(q, args...).Error
}

func TestMigration00005DownUp(t *testing.T) {
	resetData(t)
	ctx := context.Background()
	sqlDB, err := config.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	p, err := migrations.NewProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	uid := scalar[uint](t, "select id from users order by id limit 1")
	insert := `insert into orders (order_no, user_id, status, subtotal, shipping_fee, total, total_quantity,
		delivery_method, courier, shipping_payment, tracking_number,
		recipient_name, recipient_phone, shipping_province, shipping_city, shipping_district, shipping_postal, shipping_address,
		paid_at, shipped_at, returned_at)
		values (?, ?, 'RETURNED', 50000, 0, 50000, 1, ?, ?, ?, ?, 'Uji', '081234567890', ?, 'Bekasi', 'Bekasi Timur', ?, ?, now(), now(), now())`
	if err := exec(t, insert, "SPUJIRETUR01", uid, "courier", "jnt", "cod", "JT123456", "Jawa Barat", "17111", "Jl. Uji 1"); err != nil {
		t.Fatal(err)
	}
	check(t, "pickup tidak boleh punya kurir", exec(t, insert, "SPUJIPICK01", uid, "pickup", "jnt", nil, nil, "", "", "") != nil)
	check(t, "kirim tanpa alamat ditolak", exec(t, insert, "SPUJIKOSONG1", uid, "courier", "jnt", "cod", nil, "Jawa Barat", "17111", "") != nil)
	check(t, "cara kirim tidak dikenal ditolak", exec(t, insert, "SPUJIASING01", uid, "kapal", nil, nil, nil, "Jawa Barat", "17111", "Jl. Uji 2") != nil)
	check(t, "REFUNDED tanpa jumlah dana ditolak",
		exec(t, "update orders set status = 'REFUNDED' where order_no = 'SPUJIRETUR01'") != nil)
	check(t, "dana kembali lebih dari total ditolak",
		exec(t, "update orders set status = 'REFUNDED', refunded_at = now(), refund_amount = 60000 where order_no = 'SPUJIRETUR01'") != nil)

	cols := func() int {
		return scalar[int](t, `select count(*) from information_schema.columns where table_name = 'orders' and column_name in
			('delivery_method', 'courier', 'shipping_payment', 'cod_agreed_at', 'tracking_number',
			 'processed_at', 'returned_at', 'refunded_at', 'refund_amount')`)
	}
	events := func() int {
		return scalar[int](t, "select count(*) from information_schema.tables where table_name = 'order_events'")
	}
	check(t, "00005 terpasang: 9 kolom + tabel order_events", cols() == 9 && events() == 1)
	if _, err := p.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	check(t, "down: kolom & tabel hilang, RETURNED jadi SHIPPED", cols() == 0 && events() == 0 &&
		scalar[string](t, "select status from orders where order_no = 'SPUJIRETUR01'") == "SHIPPED")
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, "up lagi: baris lama jadi kirim + ongkir gratis", cols() == 9 && events() == 1 &&
		scalar[string](t, "select delivery_method || '/' || shipping_payment from orders where order_no = 'SPUJIRETUR01'") == "courier/free")
	resetData(t)
}

func TestDuplicatePaymentAfterRefund(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	buyer := registerBuyer(t, "ganda@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
	if r := call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": lav, "quantity": 1}); r.Status != 200 {
		t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
	}
	r := call(t, "POST", "/api/v1/orders", buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	if r.Status != 201 {
		t.Fatalf("checkout: %d %s", r.Status, r.Raw)
	}
	o := uint(num(r.Data()["id"]))
	pay := func() string {
		t.Helper()
		r := call(t, "POST", fmt.Sprintf("/api/v1/orders/%d/pay", o), buyer, nil)
		if r.Status != 200 {
			t.Fatalf("bayar: %d %s", r.Status, r.Raw)
		}
		return r.Data()["reference_id"].(string)
	}
	orderStatus := func() string { return scalar[string](t, "select status from orders where id = ?", o) }
	payStatus := func(ref string) string {
		return scalar[string](t, "select status from payments where reference_id = ?", ref)
	}

	ref1 := pay()
	if err := exec(t, "update payments set expires_at = now() + interval '30 seconds' where reference_id = ?", ref1); err != nil {
		t.Fatal(err)
	}
	ref2 := pay()
	check(t, "halaman bayar kedua dibuat (P02)", ref2 != ref1 && strings.HasSuffix(ref2, "P02"), ref1, ref2)
	fake.complete(ref2, 0)
	notify(t, ref2, "SUCCESS", dokuSecret)
	check(t, "P02 lunas → pesanan PAID", orderStatus() == "PAID" && payStatus(ref2) == "PAID", orderStatus())
	r = refundAll(t, owner, o)
	check(t, "pemilik mencatat dana kembali", r.Status == 200 && orderStatus() == "REFUNDED" && payStatus(ref2) == "REFUNDED", r.Status, string(r.Raw))

	fake.complete(ref1, 0)
	r = notify(t, ref1, "SUCCESS", dokuSecret)
	check(t, "pembayaran telat dari link lama → FAILED 'pembayaran ganda', pesanan tetap REFUNDED", r.Status == 200 &&
		payStatus(ref1) == "FAILED" && orderStatus() == "REFUNDED" &&
		strings.Contains(scalar[string](t, "select failure_reason from payments where reference_id = ?", ref1), "ganda"),
		r.Status, payStatus(ref1), orderStatus())
}

func TestOrderEventsAndRestock(t *testing.T) {
	resetData(t)
	rec := useRecorder(t)
	owner := ownerToken(t)
	buyer := registerBuyer(t, "riwayat@test.local")
	buyerID := scalar[uint](t, "select id from users where email = 'riwayat@test.local'")
	bs := scalar[uint](t, "select v.id from variants v join products p on p.id = v.product_id where p.code = 'botol-spray' order by v.id limit 1")
	call(t, "POST", "/api/v1/admin/inventory/adjustments", owner, map[string]any{"adjustments": []map[string]any{{"variant_id": bs, "mode": "set", "quantity": 5}}})
	stock := func() int { return scalar[int](t, "select stock from variants where id = ?", bs) }
	newOrder := func(q int) (uint, string) {
		t.Helper()
		if r := call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": bs, "quantity": q}); r.Status != 200 {
			t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
		}
		r := call(t, "POST", "/api/v1/orders", buyer, courierBody("jne", "Jawa Barat", "Bandung"))
		if r.Status != 201 {
			t.Fatalf("checkout: %d %s", r.Status, r.Raw)
		}
		return uint(num(r.Data()["id"])), r.Data()["order_no"].(string)
	}
	payOrder := func(o uint) string {
		t.Helper()
		r := call(t, "POST", fmt.Sprintf("/api/v1/orders/%d/pay", o), buyer, nil)
		ref := r.Data()["reference_id"].(string)
		fake.complete(ref, 0)
		notify(t, ref, "SUCCESS", dokuSecret)
		return ref
	}
	events := func(o uint) string {
		return scalar[string](t, "select string_agg(action, ',' order by id) from order_events where order_id = ?", o)
	}
	status := func(o uint) string { return scalar[string](t, "select status from orders where id = ?", o) }

	o1, no1 := newOrder(2)
	check(t, "pesanan dibuat: riwayat 'created' oleh pembeli", events(o1) == "created" &&
		scalar[uint](t, "select actor_user_id from order_events where order_id = ? and action = 'created'", o1) == buyerID, events(o1))
	ref1 := payOrder(o1)
	check(t, "lunas: stok 5 → 3, riwayat created,paid oleh sistem", status(o1) == "PAID" && stock() == 3 && events(o1) == "created,paid" &&
		scalar[int](t, "select count(*) from order_events where order_id = ? and action = 'paid' and actor_user_id is null", o1) == 1,
		status(o1), stock(), events(o1))
	check(t, "notifikasi 'dibayar' terkirim sekali", rec.count("paid", no1) == 1, rec.events)
	notify(t, ref1, "SUCCESS", dokuSecret)
	check(t, "notifikasi DOKU dobel → tidak mengirim notifikasi lagi", rec.count("paid", no1) == 1, rec.events)

	r := refundAll(t, owner, o1)
	check(t, "dana kembali dari PAID: stok kembali 3 → 5, jumlah = total, tercatat", r.Status == 200 && stock() == 5 &&
		scalar[int64](t, "select refund_amount from orders where id = ?", o1) == scalar[int64](t, "select total from orders where id = ?", o1) &&
		scalar[int](t, "select count(*) from stock_movements where order_id = ? and reason = 'return' and delta = 2", o1) == 1 &&
		events(o1) == "created,paid,refunded" &&
		scalar[string](t, "select data->>'restock' from order_events where order_id = ? and action = 'refunded'", o1) == "true",
		r.Status, stock(), events(o1))

	o2, _ := newOrder(2)
	if err := exec(t, "update variants set stock = 1 where id = ?", bs); err != nil {
		t.Fatal(err)
	}
	payOrder(o2)
	check(t, "stok dipotong mentok di 0 (1 - 2)", stock() == 0 &&
		scalar[int](t, "select sum(delta) from stock_movements where order_id = ?", o2) == -1, stock())
	refundAll(t, owner, o2)
	check(t, "stok yang kembali = yang benar-benar dipotong (0 → 1, bukan 2)", stock() == 1, stock())

	o3, no3 := newOrder(1)
	r = call(t, "PUT", fmt.Sprintf("/api/v1/orders/%d/cancel", o3), buyer, map[string]any{"reason": "salah pilih"})
	check(t, "pembeli batal: riwayat 'cancelled' dengan alasan & pelaku", r.Status == 200 && events(o3) == "created,cancelled" &&
		scalar[string](t, "select note from order_events where order_id = ? and action = 'cancelled'", o3) == "salah pilih" &&
		scalar[uint](t, "select actor_user_id from order_events where order_id = ? and action = 'cancelled'", o3) == buyerID, events(o3))
	check(t, "pesanan batal tidak mengirim notifikasi", rec.count("paid", no3) == 0)
}

func addToBag(t *testing.T, token string, variantID uint, qty int) {
	t.Helper()
	if r := call(t, "POST", "/api/v1/cart/items", token, map[string]any{"variant_id": variantID, "quantity": qty}); r.Status != 200 {
		t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
	}
}

func placeOrder(t *testing.T, token string, body map[string]any) (uint, string) {
	t.Helper()
	r := call(t, "POST", "/api/v1/orders", token, body)
	if r.Status != 201 {
		t.Fatalf("checkout: %d %s", r.Status, r.Raw)
	}
	return uint(num(r.Data()["id"])), r.Data()["order_no"].(string)
}

func payAndConfirm(t *testing.T, token string, orderID uint) string {
	t.Helper()
	r := call(t, "POST", fmt.Sprintf("/api/v1/orders/%d/pay", orderID), token, nil)
	if r.Status != 200 {
		t.Fatalf("bayar: %d %s", r.Status, r.Raw)
	}
	ref := r.Data()["reference_id"].(string)
	fake.complete(ref, 0)
	notify(t, ref, "SUCCESS", dokuSecret)
	return ref
}

func staffToken(t *testing.T, owner, role string) string {
	t.Helper()
	email := role + "@test.local"
	if r := call(t, "POST", "/api/v1/users", owner, map[string]any{"name": "Staf " + role, "email": email, "password": buyerPassword, "role": role}); r.Status != 201 {
		t.Fatalf("buat staf %s: %d %s", role, r.Status, r.Raw)
	}
	a, _ := login(t, "/api/v1/auth/login/admin", email, buyerPassword)
	return a
}

func refundAll(t *testing.T, token string, orderID uint) resp {
	t.Helper()
	total := scalar[int64](t, "select total from orders where id = ?", orderID)
	return call(t, "POST", fmt.Sprintf("/api/v1/admin/orders/%d/refund", orderID), token, map[string]any{"amount": total, "note": "uji"})
}

func strList(v any) []string {
	var out []string
	for _, x := range asList(v) {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func TestAdminOrdersRead(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	cs := staffToken(t, owner, "cs")
	gudang := staffToken(t, owner, "warehouse")
	buyer := registerBuyer(t, "staf-baca@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")

	addToBag(t, buyer, lav, 1)
	_, noPick := placeOrder(t, buyer, map[string]any{"delivery_method": "pickup", "recipient_name": "Ambil Sendiri", "recipient_phone": "0812 9999 0000"})
	addToBag(t, buyer, lav, 2)
	oKirim, noKirim := placeOrder(t, buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	payAndConfirm(t, buyer, oKirim)

	list := func(token, query string) resp { return call(t, "GET", "/api/v1/admin/orders"+query, token, nil) }
	orderNos := func(r resp) []string {
		var out []string
		for _, o := range asList(r.Data()["orders"]) {
			out = append(out, o.(map[string]any)["order_no"].(string))
		}
		return out
	}
	r := list(cs, "")
	first, _ := asList(r.Data()["orders"])[0].(map[string]any)
	check(t, "cs bisa melihat daftar: 2 pesanan, terbaru dulu, dengan data pembeli", r.Status == 200 && num(r.Data()["total"]) == 2 &&
		slices.Equal(orderNos(r), []string{noKirim, noPick}) && first["buyer"].(map[string]any)["email"] == "staf-baca@test.local", r.Status, string(r.Raw))
	check(t, "filter status PAID → 1", slices.Equal(orderNos(list(cs, "?status=PAID")), []string{noKirim}))
	check(t, "filter beberapa status", len(orderNos(list(cs, "?status=PAID,PENDING_PAYMENT"))) == 2)
	check(t, "status tidak dikenal → 400", list(cs, "?status=HILANG").Status == 400)
	check(t, "cari nomor pesanan (huruf kecil)", slices.Equal(orderNos(list(cs, "?q="+strings.ToLower(noPick))), []string{noPick}))
	check(t, "cari nomor HP dalam format lain", slices.Equal(orderNos(list(cs, "?q=%2B6281299990000")), []string{noPick}))
	check(t, "cari email pembeli", len(orderNos(list(cs, "?q=staf-baca"))) == 2)
	check(t, "paging: limit 1 offset 1", slices.Equal(orderNos(list(cs, "?limit=1&offset=1")), []string{noPick}) &&
		num(list(cs, "?limit=1&offset=1").Data()["total"]) == 2)
	check(t, "pembeli → 403", list(buyer, "").Status == 403)

	r = call(t, "GET", "/api/v1/admin/orders/counts", cs, nil)
	check(t, "angka per status", r.Status == 200 && num(r.Data()["PAID"]) == 1 && num(r.Data()["PENDING_PAYMENT"]) == 1 && num(r.Data()["SHIPPED"]) == 0, string(r.Raw))

	detail := func(token, ref string) resp { return call(t, "GET", "/api/v1/admin/orders/"+ref, token, nil) }
	r = detail(cs, noKirim)
	d := r.Data()
	payments := asList(d["payments"])
	check(t, "detail untuk cs: pembeli, pembayaran lunas, riwayat, tanpa aksi", r.Status == 200 &&
		d["buyer"].(map[string]any)["name"] == "Pembeli" && len(payments) == 1 && payments[0].(map[string]any)["status"] == "PAID" &&
		len(asList(d["events"])) == 2 && len(strList(d["actions"])) == 0, string(r.Raw))
	check(t, "detail untuk gudang: kemas, kirim, ganti ke ambil", slices.Equal(strList(detail(gudang, noKirim).Data()["actions"]), []string{"process", "ship", "to_pickup"}))
	check(t, "detail untuk owner: + kembalikan dana", slices.Equal(strList(detail(owner, strings.ToLower(noKirim)).Data()["actions"]), []string{"process", "ship", "to_pickup", "refund"}))
	check(t, "pesanan belum bayar: owner boleh batalkan", slices.Equal(strList(detail(owner, noPick).Data()["actions"]), []string{"cancel"}))
	check(t, "pembeli → 403", detail(buyer, noKirim).Status == 403)
	check(t, "nomor pesanan tidak ada → 404", detail(owner, "SPTIDAKADA00").Status == 404)
}

func TestAdminOrderActions(t *testing.T) {
	resetData(t)
	rec := useRecorder(t)
	owner := ownerToken(t)
	cs := staffToken(t, owner, "cs")
	gudang := staffToken(t, owner, "warehouse")
	gudangID := scalar[uint](t, "select id from users where email = 'warehouse@test.local'")
	buyer := registerBuyer(t, "aksi-staf@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")

	act := func(token, method, ref, action string, body any) resp {
		t.Helper()
		return call(t, method, "/api/v1/admin/orders/"+ref+"/"+action, token, body)
	}
	field := func(no, col string) string {
		return scalar[string](t, "select coalesce("+col+"::text, '') from orders where order_no = ?", no)
	}
	events := func(id uint) string {
		return scalar[string](t, "select string_agg(action, ',' order by id) from order_events where order_id = ?", id)
	}
	ship := func(courier, resi string) map[string]any {
		return map[string]any{"courier": courier, "tracking_number": resi}
	}

	addToBag(t, buyer, lav, 1)
	o1, no1 := placeOrder(t, buyer, courierBody("jnt", "Papua", "Jayapura"))
	payAndConfirm(t, buyer, o1)

	check(t, "cs tidak boleh mengemas → 403", act(cs, "POST", no1, "process", nil).Status == 403)
	check(t, "pembeli → 403", act(buyer, "POST", no1, "process", nil).Status == 403)
	check(t, "pesanan tidak ada → 404", act(gudang, "POST", "SPTIDAKADA00", "process", nil).Status == 404)
	r := act(gudang, "POST", no1, "process", nil)
	check(t, "gudang mengemas tanpa body: PROCESSING, aksi berikutnya kirim atau ganti ke ambil", r.Status == 200 &&
		r.Data()["status"] == "PROCESSING" && slices.Equal(strList(r.Data()["actions"]), []string{"ship", "to_pickup"}) &&
		field(no1, "processed_at") != "" && rec.count("ready", no1) == 0, r.Status, string(r.Raw))
	check(t, "kemas dua kali → 409", act(gudang, "POST", no1, "process", nil).Status == 409)
	check(t, "body bukan JSON → 400", act(gudang, "POST", no1, "ship", []byte("{")).Status == 400)
	check(t, "kirim tanpa body → 400", act(gudang, "POST", no1, "ship", nil).Status == 400)
	check(t, "kirim J&T tanpa resi → 400", act(gudang, "POST", no1, "ship", ship("jnt", " ")).Status == 400)
	check(t, "resi terlalu pendek → 400", act(gudang, "POST", no1, "ship", ship("jnt", "JP1")).Status == 400)
	check(t, "resi berisi simbol → 400", act(gudang, "POST", no1, "ship", ship("jnt", "JP12345/678")).Status == 400)
	check(t, "kurir tidak dikenal → 400", act(gudang, "POST", no1, "ship", ship("pos", "JP1234567890")).Status == 400)
	check(t, "aksi yang gagal tidak mengirim notifikasi", rec.count("shipped", no1) == 0)

	r = act(gudang, "POST", no1, "ship", ship("JNT", " jp 1234 5678 90 "))
	d := r.Data()
	check(t, "kirim: resi dirapikan, ongkir tetap COD, notifikasi kirim sekali", r.Status == 200 && d["status"] == "SHIPPED" &&
		d["tracking_number"] == "JP1234567890" && d["courier"] == "jnt" && d["shipping_payment"] == "cod" &&
		field(no1, "shipped_at") != "" && rec.count("shipped", no1) == 1 &&
		slices.Equal(strList(d["actions"]), []string{"update_shipping", "return", "complete"}), string(r.Raw))
	check(t, "cs tidak boleh mengubah resi → 403", act(cs, "PATCH", no1, "shipping", ship("jne", "CGK123456789")).Status == 403)
	r = act(gudang, "PATCH", no1, "shipping", map[string]any{"courier": "jne", "tracking_number": "cgk123456789", "note": "salah pilih kurir"})
	check(t, "betulkan kurir dan resi: resi lama tercatat, status tetap, tanpa notifikasi baru", r.Status == 200 &&
		r.Data()["status"] == "SHIPPED" && r.Data()["courier"] == "jne" && r.Data()["tracking_number"] == "CGK123456789" &&
		scalar[string](t, "select data->>'previous_tracking_number' from order_events where order_id = ? and action = 'shipping_updated'", o1) == "JP1234567890" &&
		rec.count("shipped", no1) == 1, string(r.Raw))
	r = act(gudang, "PATCH", no1, "shipping", ship("jne", "CGK123456789"))
	check(t, "simpan ulang data yang sama: 200 tanpa catatan baru", r.Status == 200 &&
		scalar[int](t, "select count(*) from order_events where order_id = ? and action = 'shipping_updated'", o1) == 1)

	r = act(gudang, "POST", no1, "return", map[string]any{"note": "COD ditolak, pembeli tidak mau bayar ongkir"})
	check(t, "paket kembali: RETURNED, waktu dan catatan tersimpan, notifikasi sekali, bisa dikirim ulang", r.Status == 200 &&
		r.Data()["status"] == "RETURNED" && field(no1, "returned_at") != "" && rec.count("returned", no1) == 1 &&
		scalar[string](t, "select note from order_events where order_id = ? and action = 'returned'", o1) == "COD ditolak, pembeli tidak mau bayar ongkir" &&
		slices.Equal(strList(r.Data()["actions"]), []string{"ship"}), string(r.Raw))
	check(t, "kirim ulang dengan resi yang sama → 400", act(gudang, "POST", no1, "ship", ship("jne", "cgk 1234 56789")).Status == 400)
	r = act(gudang, "POST", no1, "ship", ship("jne", "CGK987654321"))
	check(t, "kirim ulang: ongkir sudah dibayar, resi lama tercatat, notifikasi kirim kedua", r.Status == 200 &&
		r.Data()["status"] == "SHIPPED" && r.Data()["shipping_payment"] == "paid" && r.Data()["tracking_number"] == "CGK987654321" &&
		rec.count("shipped", no1) == 2 &&
		scalar[string](t, "select data->>'previous_tracking_number' from order_events where order_id = ? and action = 'shipped' order by id desc limit 1", o1) == "CGK123456789", string(r.Raw))
	r = act(gudang, "POST", no1, "complete", nil)
	check(t, "selesai: COMPLETED dan gudang tidak punya aksi lagi", r.Status == 200 && r.Data()["status"] == "COMPLETED" &&
		len(strList(r.Data()["actions"])) == 0 && field(no1, "completed_at") != "", string(r.Raw))
	check(t, "selesai dua kali → 409", act(gudang, "POST", no1, "complete", nil).Status == 409)
	check(t, "riwayat lengkap, tampil juga di detail", events(o1) == "created,paid,processed,shipped,shipping_updated,returned,shipped,completed" &&
		len(asList(r.Data()["events"])) == 8, events(o1))
	check(t, "aksi staf tercatat atas nama gudang", scalar[int](t,
		"select count(*) from order_events where order_id = ? and action not in ('created', 'paid') and actor_user_id = ?", o1, gudangID) == 6)

	addToBag(t, buyer, lav, 1)
	o2, no2 := placeOrder(t, buyer, map[string]any{"delivery_method": "pickup", "recipient_name": "Ambil Sendiri", "recipient_phone": "081299990000"})
	payAndConfirm(t, buyer, o2)
	check(t, "ambil di toko tidak bisa dikirim → 409", act(gudang, "POST", no2, "ship", ship("jne", "CGK111111111")).Status == 409)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, _ := http.NewRequest("POST", srv.URL+"/api/v1/admin/orders/"+no2+"/process", nil)
			req.Header.Set("Authorization", "Bearer "+gudang)
			if res, err := http.DefaultClient.Do(req); err == nil {
				codes[i] = res.StatusCode
				res.Body.Close()
			}
		}(i)
	}
	wg.Wait()
	slices.Sort(codes)
	check(t, "klik ganda bersamaan: satu berhasil, satu 409, notifikasi siap diambil sekali", slices.Equal(codes, []int{200, 409}) &&
		field(no2, "status") == "PROCESSING" && rec.count("ready", no2) == 1, codes, rec.events)
	r = call(t, "GET", "/api/v1/admin/orders/"+no2, gudang, nil)
	check(t, "siap diambil: aksi berikutnya hanya selesai", slices.Equal(strList(r.Data()["actions"]), []string{"complete"}), string(r.Raw))
	r = act(gudang, "POST", no2, "complete", nil)
	check(t, "sudah diambil: COMPLETED", r.Status == 200 && r.Data()["status"] == "COMPLETED", string(r.Raw))

	addToBag(t, buyer, lav, 1)
	o3, no3 := placeOrder(t, buyer, courierBody("wahana", "DKI Jakarta", "Jakarta Selatan"))
	payAndConfirm(t, buyer, o3)
	r = act(gudang, "PATCH", no3, "delivery", map[string]any{"delivery_method": "pickup"})
	check(t, "ganti ke ambil saat PAID: kurir dan ongkir dikosongkan, belum siap diambil", r.Status == 200 &&
		r.Data()["delivery_method"] == "pickup" && r.Data()["courier"] == nil && r.Data()["shipping_payment"] == nil &&
		r.Data()["status"] == "PAID" && rec.count("ready", no3) == 0 && rec.count("paid", no3) == 1 &&
		slices.Equal(strList(r.Data()["actions"]), []string{"process"}) && events(o3) == "created,paid,delivery_changed", string(r.Raw))

	addToBag(t, buyer, lav, 1)
	o4, no4 := placeOrder(t, buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	payAndConfirm(t, buyer, o4)
	act(gudang, "POST", no4, "process", nil)
	r = act(gudang, "PATCH", no4, "delivery", map[string]any{"delivery_method": "pickup", "note": "pembeli minta ambil sendiri"})
	check(t, "ganti ke ambil saat dikemas: langsung siap diambil, notifikasi sekali, kurir lama tercatat", r.Status == 200 &&
		r.Data()["status"] == "PROCESSING" && r.Data()["delivery_method"] == "pickup" && rec.count("ready", no4) == 1 &&
		scalar[string](t, "select data->>'previous_courier' from order_events where order_id = ? and action = 'delivery_changed'", o4) == "jne", string(r.Raw))
	check(t, "ganti lagi → 409", act(gudang, "PATCH", no4, "delivery", map[string]any{"delivery_method": "pickup"}).Status == 409)
	check(t, "ganti ke kirim tidak didukung → 400", act(gudang, "PATCH", no4, "delivery", map[string]any{"delivery_method": "courier"}).Status == 400)

	bs := scalar[uint](t, "select v.id from variants v join products p on p.id = v.product_id where p.code = 'botol-spray' order by v.id limit 1")
	call(t, "POST", "/api/v1/admin/inventory/adjustments", owner, map[string]any{"adjustments": []map[string]any{{"variant_id": bs, "mode": "set", "quantity": 5}}})
	addToBag(t, buyer, bs, 2)
	o5, no5 := placeOrder(t, buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	r = call(t, "POST", fmt.Sprintf("/api/v1/orders/%d/pay", o5), buyer, nil)
	ref5, _ := r.Data()["reference_id"].(string)
	fake.choose(ref5, "VIRTUAL_ACCOUNT", "VIRTUAL_ACCOUNT_BRI")
	reserved := func() int { return scalar[int](t, "select reserved from variants where id = ?", bs) }
	check(t, "pesanan belum bayar menahan 2 stok", reserved() == 2, reserved())
	check(t, "gudang tidak boleh membatalkan → 403", act(gudang, "POST", no5, "cancel", map[string]any{"reason": "stok habis"}).Status == 403)
	check(t, "batal dengan alasan kosong → 400", act(owner, "POST", no5, "cancel", map[string]any{"reason": "  "}).Status == 400)
	check(t, "batal tanpa body → 400", act(owner, "POST", no5, "cancel", nil).Status == 400)
	r = act(owner, "POST", no5, "cancel", map[string]any{"reason": "stok habis"})
	pays := asList(r.Data()["payments"])
	check(t, "owner membatalkan: alasan tersimpan, stok tertahan dilepas, halaman DOKU ditutup", r.Status == 200 &&
		r.Data()["status"] == "CANCELLED" && field(no5, "cancel_reason") == "stok habis" && reserved() == 0 &&
		fake.status(ref5) == "CANCELLED" && len(pays) == 1 && pays[0].(map[string]any)["status"] == "CANCELLED" &&
		events(o5) == "created,cancelled", r.Status, string(r.Raw), reserved(), fake.status(ref5))
	check(t, "batal dua kali → 409", act(owner, "POST", no5, "cancel", map[string]any{"reason": "stok habis"}).Status == 409)
}

func TestAdminRefund(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	gudang := staffToken(t, owner, "warehouse")
	admin := staffToken(t, owner, "admin")
	buyer := registerBuyer(t, "dana-kembali@test.local")
	bs := scalar[uint](t, "select v.id from variants v join products p on p.id = v.product_id where p.code = 'botol-spray' order by v.id limit 1")
	call(t, "POST", "/api/v1/admin/inventory/adjustments", owner, map[string]any{"adjustments": []map[string]any{{"variant_id": bs, "mode": "set", "quantity": 10}}})
	stock := func() int { return scalar[int](t, "select stock from variants where id = ?", bs) }
	refund := func(token, no string, body any) resp {
		t.Helper()
		return call(t, "POST", "/api/v1/admin/orders/"+no+"/refund", token, body)
	}
	staff := func(no, action string, body any) {
		t.Helper()
		if r := call(t, "POST", "/api/v1/admin/orders/"+no+"/"+action, gudang, body); r.Status != 200 {
			t.Fatalf("%s %s: %d %s", action, no, r.Status, r.Raw)
		}
	}
	newPaid := func(qty int) (uint, string, int64) {
		t.Helper()
		addToBag(t, buyer, bs, qty)
		id, no := placeOrder(t, buyer, courierBody("jnt", "Jawa Barat", "Bandung"))
		payAndConfirm(t, buyer, id)
		return id, no, scalar[int64](t, "select total from orders where id = ?", id)
	}
	refundEvent := func(id uint, field string) string {
		return scalar[string](t, "select coalesce(data->>'"+field+"', note) from order_events where order_id = ? and action = 'refunded'", id)
	}

	o1, no1, total1 := newPaid(2)
	staff(no1, "ship", map[string]any{"courier": "jnt", "tracking_number": "JP5550001111"})
	staff(no1, "return", map[string]any{"note": "COD ditolak"})
	check(t, "stok terpotong 10 → 8", stock() == 8, stock())
	check(t, "gudang tidak boleh mencatat dana kembali → 403", refund(gudang, no1, map[string]any{"amount": total1, "note": "x"}).Status == 403)
	check(t, "tanpa jumlah → 400", refund(owner, no1, map[string]any{"note": "x"}).Status == 400)
	check(t, "tanpa alasan → 400", refund(owner, no1, map[string]any{"amount": total1, "note": "  "}).Status == 400)
	check(t, "jumlah negatif → 400", refund(owner, no1, map[string]any{"amount": -1, "note": "x"}).Status == 400)
	check(t, "lebih dari total → 400 dan tidak ada yang berubah", refund(owner, no1, map[string]any{"amount": total1 + 1, "note": "x"}).Status == 400 &&
		scalar[string](t, "select status from orders where id = ?", o1) == "RETURNED" && stock() == 8)
	r := refund(admin, no1, map[string]any{"amount": total1 - 3000, "note": "COD ditolak, dipotong ongkir pergi-pulang"})
	d := r.Data()
	pays := asList(d["payments"])
	check(t, "admin mencatat dana kembali sebagian dari RETURNED: jumlah tersimpan, stok kembali 8 → 10, pembayaran REFUNDED", r.Status == 200 &&
		d["status"] == "REFUNDED" && num(d["refund_amount"]) == float64(total1-3000) && d["refunded_at"] != nil && stock() == 10 &&
		len(pays) == 1 && pays[0].(map[string]any)["status"] == "REFUNDED" &&
		refundEvent(o1, "refund_amount") == fmt.Sprint(total1-3000) && refundEvent(o1, "restock") == "true" &&
		scalar[string](t, "select note from order_events where order_id = ? and action = 'refunded'", o1) == "COD ditolak, dipotong ongkir pergi-pulang",
		string(r.Raw), stock())
	check(t, "dana kembali dua kali → 409", refund(owner, no1, map[string]any{"amount": 0, "note": "x"}).Status == 409)

	o2, no2, total2 := newPaid(1)
	staff(no2, "ship", map[string]any{"courier": "jnt", "tracking_number": "JP5550002222"})
	staff(no2, "complete", nil)
	before := stock()
	r = refund(owner, no2, map[string]any{"amount": total2, "note": "barang rusak saat tiba"})
	check(t, "dana kembali dari COMPLETED: stok tidak kembali secara default", r.Status == 200 && stock() == before &&
		refundEvent(o2, "restock") == "false", r.Status, stock(), before)

	o3, no3, total3 := newPaid(1)
	before = stock()
	r = refund(owner, no3, map[string]any{"amount": total3, "note": "barang ternyata tidak ada", "restock": false})
	check(t, "restock false dari PAID: stok tetap", r.Status == 200 && stock() == before && refundEvent(o3, "restock") == "false", r.Status, stock(), before)
}

type downGateway struct{ *fakeDoku }

func (downGateway) GetStatus(context.Context, string) (*doku.Status, error) {
	return nil, errors.New("doku tidak bisa dihubungi")
}

func TestPaymentCheck(t *testing.T) {
	resetData(t)
	rec := useRecorder(t)
	t.Cleanup(func() { paymentservices.Configure(fake, paymentSettings) })
	buyer := registerBuyer(t, "cek-bayar@test.local")
	other := registerBuyer(t, "orang-lain@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
	checkPay := func(token, ref string) resp {
		t.Helper()
		return call(t, "POST", "/api/v1/orders/"+ref+"/pay/check", token, nil)
	}
	startPay := func(id uint) string {
		t.Helper()
		r := call(t, "POST", fmt.Sprintf("/api/v1/orders/%d/pay", id), buyer, nil)
		if r.Status != 200 {
			t.Fatalf("bayar: %d %s", r.Status, r.Raw)
		}
		return r.Data()["reference_id"].(string)
	}
	unprocessed := func(ref string) int {
		return scalar[int](t, "select count(*) from payment_events where provider_payment_id = ? and processed_at is null", ref)
	}

	addToBag(t, buyer, lav, 1)
	o1, no1 := placeOrder(t, buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	r := checkPay(buyer, no1)
	check(t, "belum ada halaman bayar: pesanan dikembalikan apa adanya", r.Status == 200 && r.Data()["status"] == "PENDING_PAYMENT", r.Status, string(r.Raw))
	ref1 := startPay(o1)
	r = checkPay(buyer, no1)
	check(t, "belum dibayar di DOKU: tetap menunggu", r.Status == 200 && r.Data()["status"] == "PENDING_PAYMENT", r.Status)
	check(t, "pesanan orang lain → 404", checkPay(other, no1).Status == 404)
	check(t, "tanpa login → 401", checkPay("", no1).Status == 401)

	fake.choose(ref1, "VIRTUAL_ACCOUNT", "VIRTUAL_ACCOUNT_BRI")
	check(t, "notifikasi lunas datang saat DOKU masih PENDING → 503, belum terproses", notify(t, ref1, "SUCCESS", dokuSecret).Status == 503 &&
		unprocessed(ref1) == 1)
	fake.complete(ref1, 0)
	r = checkPay(buyer, strings.ToLower(no1))
	check(t, "lunas di DOKU sebelum webhook sampai: cek langsung → PAID, notifikasi sekali, catatan webhook selesai", r.Status == 200 &&
		r.Data()["status"] == "PAID" && rec.count("paid", no1) == 1 && unprocessed(ref1) == 0, r.Status, string(r.Raw))
	r = checkPay(buyer, fmt.Sprint(o1))
	check(t, "cek lagi pakai ID: tetap PAID tanpa notifikasi kedua, tanpa data internal DOKU", r.Status == 200 &&
		r.Data()["status"] == "PAID" && rec.count("paid", no1) == 1 &&
		!strings.Contains(string(r.Raw), "provider_session_id") && !strings.Contains(string(r.Raw), "failure_reason"), string(r.Raw))

	addToBag(t, buyer, lav, 1)
	o2, no2 := placeOrder(t, buyer, courierBody("jne", "Jawa Barat", "Bandung"))
	startPay(o2)
	paymentservices.Configure(downGateway{fake}, paymentSettings)
	check(t, "DOKU tidak bisa dihubungi → 502", checkPay(buyer, no2).Status == 502)
	r = checkPay(buyer, no1)
	check(t, "pesanan yang sudah lunas tidak perlu DOKU → 200", r.Status == 200 && r.Data()["status"] == "PAID", r.Status)
	paymentservices.Configure(nil, paymentservices.Settings{})
	check(t, "pembayaran belum dikonfigurasi → 503", checkPay(buyer, no2).Status == 503)
	paymentservices.Configure(fake, paymentSettings)

	ctx := context.Background()
	keys, err := config.RedisClient.Keys(ctx, "rl:pay-check:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) > 0 {
		config.RedisClient.Del(ctx, keys...)
	}
	ok := 0
	for range 20 {
		if checkPay(buyer, no1).Status == 200 {
			ok++
		}
	}
	r = checkPay(buyer, no1)
	check(t, "20 cek per menit boleh, ke-21 → 429 + Retry-After", ok == 20 && r.Status == 429 && r.Header.Get("Retry-After") != "", ok, r.Status)
}
