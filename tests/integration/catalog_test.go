//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"backend/migrations"
	"backend/src/config"
	"backend/src/config/seeders"
)

func findVariant(list []any, pred func(map[string]any) bool) map[string]any {
	for _, v := range list {
		if m, ok := v.(map[string]any); ok && pred(m) {
			return m
		}
	}
	return nil
}

func adminVariant(t *testing.T, product map[string]any, volume int, conc string) map[string]any {
	t.Helper()
	v := findVariant(product["variants"].([]any), func(m map[string]any) bool {
		size, _ := m["size"].(map[string]any)
		return size != nil && int(num(size["volume_ml"])) == volume && m["concentration"] == conc
	})
	if v == nil {
		t.Fatalf("varian %d ml %s tidak ada: %s", volume, conc, j(product["variants"]))
	}
	return v
}

func TestCatalogAndCheckout(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)

	// ---------------- katalog publik
	r := call(t, "GET", "/api/v1/categories", "", nil)
	check(t, "kategori publik", r.Status == 200 && len(r.List()) > 0, r.Status)
	catID := num(r.List()[0].(map[string]any)["id"])
	r = call(t, "GET", "/api/v1/sizes", "", nil)
	check(t, "ukuran default 20/30/50 ml, botol Rp5.000", r.Status == 200 && len(r.List()) == 3 &&
		num(r.List()[1].(map[string]any)["bottle_price"]) == 5000, j(r.List()))
	r = call(t, "GET", "/api/v1/products?kind=perfume&q=lavender", "", nil)
	card := findVariant(r.List(), func(m map[string]any) bool { return m["slug"] == "lavender" })
	check(t, "kartu Lavender: harga 20 ml campur s/d 50 ml murni (rumus tarif × ml + botol)", card != nil &&
		num(card["price_min"]) == 1500*20+5000 && num(card["price_max"]) == 3000*50+5000 && card["in_stock"] == true, j(card))
	check(t, "filter note tidak dikenal → 400", call(t, "GET", "/api/v1/products?note=tidak-ada", "", nil).Status == 400)
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	dg := findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool { return m["code"] == "lavender-30-murni" })
	check(t, "detail Lavender: 6 varian (3 ukuran × 2 tipe), 30 ml murni = Rp95.000, stok tidak dihitung",
		r.Status == 200 && len(r.Data()["variants"].([]any)) == 6 && dg != nil && num(dg["price"]) == 95000 &&
			dg["available"] == nil && dg["in_stock"] == true, r.Status)
	check(t, "produk tidak ada → 404", call(t, "GET", "/api/v1/products/tidak-ada", "", nil).Status == 404)

	productPath := fmt.Sprintf("/api/v1/admin/products/%v", card["id"])
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	_, shown := r.Data()["inspired_by"]
	check(t, "inspired_by kosong: key tidak ada di detail publik", r.Status == 200 && !shown, string(r.Raw))
	r = call(t, "PATCH", productPath, owner, map[string]any{"inspired_by": "Merek Acuan Uji"})
	check(t, "admin mengisi inspired_by", r.Status == 200 && r.Data()["inspired_by"] == "Merek Acuan Uji", r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	check(t, "detail publik menampilkan inspired_by", r.Status == 200 && r.Data()["inspired_by"] == "Merek Acuan Uji", string(r.Raw))
	r = call(t, "GET", "/api/v1/products?q=acuan", "", nil)
	found := findVariant(r.List(), func(m map[string]any) bool { return m["slug"] == "lavender" })
	check(t, "cari teks inspired_by → produknya ketemu, kartu menampilkannya", r.Status == 200 && len(r.List()) == 1 &&
		found != nil && found["inspired_by"] == "Merek Acuan Uji", j(r.List()))
	r = call(t, "PATCH", productPath, owner, map[string]any{"inspired_by": ""})
	check(t, "admin mengosongkan inspired_by", r.Status == 200, r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	_, shown = r.Data()["inspired_by"]
	check(t, "setelah dikosongkan, key hilang lagi dari detail publik", r.Status == 200 && !shown, string(r.Raw))

	// ---------------- admin: produk parfum baru
	check(t, "input produk tidak valid → 400", call(t, "POST", "/api/v1/admin/products", owner, map[string]any{"kind": "x", "category_id": catID, "name": "X"}).Status == 400)
	r = call(t, "POST", "/api/v1/admin/products", owner, map[string]any{"kind": "perfume", "category_id": catID, "name": "Uji Wangi",
		"grade": "regular", "note_primary": "fresh", "note_secondary": "woody"})
	pid := num(r.Data()["id"])
	check(t, "buat produk parfum → 201 draft, track_stock false", r.Status == 201 && r.Data()["status"] == "draft" && r.Data()["track_stock"] == false, r.Status, string(r.Raw))
	r = call(t, "POST", fmt.Sprintf("/api/v1/admin/products/%v/scents", pid), owner, map[string]any{"name": "Pagi", "price_per_ml_murni": 2000, "price_per_ml_campur": 1000})
	check(t, "tambah wangian → 6 kombinasi otomatis", r.Status == 201 && len(r.Data()["variants"].([]any)) == 6, r.Status)
	v30 := adminVariant(t, r.Data(), 30, "murni")
	check(t, "harga rumus terlihat admin (2.000 × 30 + 5.000), belum dijual karena draft",
		num(v30["list_price"]) == 65000 && num(v30["price_per_ml"]) == 2000 && num(v30["bottle_price"]) == 5000 && v30["sellable"] == false, j(v30))
	check(t, "produk draft tidak tampil publik", call(t, "GET", "/api/v1/products/uji-wangi", "", nil).Status == 404)
	r = call(t, "PATCH", fmt.Sprintf("/api/v1/admin/products/%v", pid), owner, map[string]any{"status": "active"})
	check(t, "aktifkan produk", r.Status == 200 && r.Data()["status"] == "active", r.Status)
	r = call(t, "GET", "/api/v1/products/uji-wangi", "", nil)
	check(t, "produk aktif tampil publik dengan 6 varian", r.Status == 200 && len(r.Data()["variants"].([]any)) == 6, r.Status)

	r = call(t, "PATCH", "/api/v1/admin/variants", owner, map[string]any{"variants": []map[string]any{{"id": v30["id"], "price": 60000}}})
	check(t, "harga khusus massal → updated 1", r.Status == 200 && num(r.Data()["updated"]) == 1, r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/products/uji-wangi", "", nil)
	pv := findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool { return num(m["id"]) == num(v30["id"]) })
	check(t, "harga khusus mengalahkan rumus", pv != nil && num(pv["price"]) == 60000, j(pv))

	r = call(t, "PATCH", fmt.Sprintf("/api/v1/admin/products/%v/rates", pid), owner, map[string]any{"price_per_ml_campur": 1200})
	check(t, "ubah tarif campur semua wangian (20 ml = 1.200 × 20 + 5.000)", r.Status == 200 && num(adminVariant(t, r.Data(), 20, "campur")["list_price"]) == 29000, r.Status)

	r = call(t, "POST", "/api/v1/admin/sizes", owner, map[string]any{"volume_ml": 10, "bottle_price": 4000})
	size10 := num(r.Data()["id"])
	check(t, "tambah ukuran 10 ml (bukan default)", r.Status == 201 && r.Data()["is_default"] == false && r.Data()["label"] == "10 ml", r.Status, string(r.Raw))
	r = call(t, "PATCH", fmt.Sprintf("/api/v1/admin/sizes/%v", size10), owner, map[string]any{"weight_gram": 40})
	check(t, "ubah ukuran", r.Status == 200 && num(r.Data()["weight_gram"]) == 40, r.Status)
	check(t, "daftar ukuran admin (4)", len(call(t, "GET", "/api/v1/admin/sizes", owner, nil).List()) == 4)
	r = call(t, "PUT", fmt.Sprintf("/api/v1/admin/products/%v/sizes", pid), owner, map[string]any{"size_ids": []any{size10}})
	check(t, "ukuran khusus produk = 10 ml saja; kombinasinya langsung dibuat", r.Status == 200 && len(r.Data()["variants"].([]any)) == 8, r.Status)
	r = call(t, "POST", fmt.Sprintf("/api/v1/admin/products/%v/variants/generate", pid), owner, nil)
	check(t, "buat kombinasi lagi → 0 (sudah lengkap, idempoten)", r.Status == 200 && num(r.Data()["created"]) == 0, r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/products/uji-wangi", "", nil)
	v10 := findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool {
		return strings.HasSuffix(m["code"].(string), "-10-murni")
	})
	check(t, "publik hanya ukuran 10 ml (2.000 × 10 + 4.000 = 24.000)", len(r.Data()["size_options"].([]any)) == 1 &&
		len(r.Data()["variants"].([]any)) == 2 && v10 != nil && num(v10["price"]) == 24000, j(r.Data()["variants"]))

	r = call(t, "POST", fmt.Sprintf("/api/v1/admin/products/%v/images", pid), owner, map[string]any{"url": "https://cdn.test/uji.jpg"})
	check(t, "tambah foto (link CDN)", r.Status == 201 && len(r.Data()["images"].([]any)) == 1, r.Status, string(r.Raw))
	img := num(r.Data()["images"].([]any)[0].(map[string]any)["id"])
	check(t, "ubah foto", call(t, "PATCH", fmt.Sprintf("/api/v1/admin/images/%v", img), owner, map[string]any{"sort_order": 0}).Status == 200)
	r = call(t, "DELETE", fmt.Sprintf("/api/v1/admin/images/%v", img), owner, nil)
	check(t, "hapus foto", r.Status == 200 && r.Data()["images"] == nil, r.Status)
	sid := scalar[uint](t, "select id from scents where product_id = ?", pid)
	scentPath := fmt.Sprintf("/api/v1/admin/scents/%d", sid)
	peminat := registerBuyer(t, "peminat@test.local")
	check(t, "sebelum bibit habis: parfum bisa masuk keranjang", call(t, "POST", "/api/v1/cart/items", peminat,
		map[string]any{"variant_id": v10["id"], "quantity": 1}).Status == 200)
	r = call(t, "PATCH", scentPath, owner, map[string]any{"out_of_stock": true})
	check(t, "tandai bibit habis → wangian tetap aktif", r.Status == 200 && r.Data()["out_of_stock"] == true && r.Data()["is_active"] == true, r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/products/uji-wangi", "", nil)
	habis := findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool { return num(m["id"]) == num(v10["id"]) })
	check(t, "bibit habis: halaman produk tetap ada, pilihan dan harganya tetap, in_stock false", r.Status == 200 && r.Data()["in_stock"] == false &&
		len(r.Data()["variants"].([]any)) == 2 && len(r.Data()["scent_options"].([]any)) == 1 &&
		habis != nil && habis["in_stock"] == false && num(habis["price"]) == 24000, string(r.Raw))
	r = call(t, "GET", "/api/v1/products?q=uji+wangi", "", nil)
	kartu := findVariant(r.List(), func(m map[string]any) bool { return m["slug"] == "uji-wangi" })
	check(t, "bibit habis: kartu tetap di daftar dengan in_stock false", kartu != nil && kartu["in_stock"] == false && num(kartu["price_min"]) > 0, j(r.List()))
	check(t, "bibit habis: tidak bisa masuk keranjang", call(t, "POST", "/api/v1/cart/items", peminat,
		map[string]any{"variant_id": v10["id"], "quantity": 1}).Status == 400)
	r = call(t, "GET", "/api/v1/cart", peminat, nil)
	check(t, "bibit habis: item di keranjang jadi tidak tersedia dan tidak dihitung", r.Status == 200 && len(r.Data()["items"].([]any)) == 1 &&
		r.Data()["items"].([]any)[0].(map[string]any)["available"] == false && num(r.Data()["total_price"]) == 0, string(r.Raw))
	check(t, "bibit habis: checkout ditolak", call(t, "POST", "/api/v1/orders", peminat, map[string]any{"delivery_method": "pickup",
		"recipient_name": "Peminat", "recipient_phone": "081234567890"}).Status == 400)
	r = call(t, "GET", fmt.Sprintf("/api/v1/admin/products/%v", pid), owner, nil)
	check(t, "bibit habis: admin melihat tandanya, variannya tidak sellable", r.Status == 200 &&
		r.Data()["scents"].([]any)[0].(map[string]any)["out_of_stock"] == true && adminVariant(t, r.Data(), 10, "murni")["sellable"] == false, string(r.Raw))
	r = call(t, "PATCH", scentPath, owner, map[string]any{"out_of_stock": false})
	check(t, "bibit ada lagi → bisa dibeli lagi", r.Status == 200 && r.Data()["out_of_stock"] == false &&
		call(t, "GET", "/api/v1/products/uji-wangi", "", nil).Data()["in_stock"] == true &&
		call(t, "GET", "/api/v1/cart", peminat, nil).Data()["items"].([]any)[0].(map[string]any)["available"] == true, r.Status, string(r.Raw))
	check(t, "kosongkan keranjang peminat", call(t, "DELETE", "/api/v1/cart", peminat, nil).Status == 200)
	r = call(t, "PATCH", scentPath, owner, map[string]any{"is_active": false})
	check(t, "nonaktifkan wangian → produk hilang dari publik", r.Status == 200 && r.Data()["is_active"] == false &&
		call(t, "GET", "/api/v1/products/uji-wangi", "", nil).Status == 404, r.Status)
	check(t, "daftar produk admin termasuk semua status", len(call(t, "GET", "/api/v1/admin/products", owner, nil).List()) > 50)

	// ---------------- produk umum, keranjang, checkout
	bsID := scalar[uint](t, "select v.id from variants v join products p on p.id = v.product_id where p.code = 'botol-spray' order by v.id limit 1")
	bsProd := scalar[uint](t, "select id from products where code = 'botol-spray'")
	dgID := num(dg["id"])
	r = call(t, "GET", "/api/v1/products/botol-spray", "", nil)
	bs := r.Data()["variants"].([]any)[0].(map[string]any)
	check(t, "produk umum: stok dihitung (0), in_stock false", num(bs["available"]) == 0 && bs["in_stock"] == false, j(bs))

	buyer := registerBuyer(t, "pembeli@test.local")
	check(t, "checkout keranjang kosong → 400", call(t, "POST", "/api/v1/orders", buyer, map[string]any{"delivery_method": "pickup",
		"recipient_name": "A", "recipient_phone": "081234567890"}).Status == 400)
	r = call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": dgID, "quantity": 50})
	items := r.Data()["items"].([]any)
	check(t, "parfum: tambah 50 pcs tanpa batas stok (stock null)", r.Status == 200 && items[0].(map[string]any)["stock"] == nil, r.Status)
	itemID := num(items[0].(map[string]any)["id"])
	check(t, "ubah jumlah item", call(t, "PUT", fmt.Sprintf("/api/v1/cart/items/%v", itemID), buyer, map[string]any{"quantity": 2}).Status == 200)
	check(t, "produk umum stok 0 ditolak", call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": bsID, "quantity": 1}).Status == 400)
	r = call(t, "POST", "/api/v1/admin/inventory/adjustments", owner, map[string]any{"adjustments": []map[string]any{{"variant_id": bsID, "mode": "add", "quantity": 4}}})
	lvl := r.List()[0].(map[string]any)
	check(t, "restock +4", r.Status == 200 && num(lvl["stock"]) == 4 && num(lvl["available"]) == 4, r.Status, string(r.Raw))
	check(t, "tambah 3 botol spray", call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": bsID, "quantity": 3}).Status == 200)
	r = call(t, "GET", "/api/v1/cart/", buyer, nil) // garis miring di akhir tetap dilayani
	check(t, "keranjang: 2 × 95.000 + 3 × 5.000 = 205.000", r.Status == 200 && num(r.Data()["total_price"]) == 205000, r.Status, string(r.Raw))
	addr := map[string]any{"delivery_method": "courier", "courier": "jnt", "cod_terms_accepted": true,
		"recipient_name": "Pembeli", "recipient_phone": "081234567890", "province": "Jawa Barat", "city": "Karawang",
		"district": "Telukjambe", "postal_code": "41361", "address": "Jl. Contoh 1"}
	r = call(t, "POST", "/api/v1/orders", buyer, addr)
	b := string(r.Raw)
	check(t, "checkout → 201 snapshot (tarif 3.000, botol 5.000, track_stock)", r.Status == 201 && strings.Contains(b, `"unit_price":95000`) &&
		strings.Contains(b, `"price_per_ml":3000`) && strings.Contains(b, `"bottle_price":5000`) && strings.Contains(b, `"track_stock":false`) &&
		strings.Contains(b, `"track_stock":true`) && num(r.Data()["total"]) == 205000, r.Status, b)
	oid := num(r.Data()["id"])
	check(t, "hanya botol spray yang di-reserve (3)", scalar[int](t, "select reserved from variants where id = ?", bsID) == 3 &&
		scalar[int](t, "select stock + reserved from variants where id = ?", dgID) == 0)
	check(t, "keranjang kosong setelah checkout", len(call(t, "GET", "/api/v1/cart", buyer, nil).Data()["items"].([]any)) == 0)
	r = call(t, "GET", fmt.Sprintf("/api/v1/admin/orders/%v", oid), owner, nil)
	check(t, "belum bayar: staf hanya bisa membatalkan, tidak bisa menandai lunas", strings.Join(strList(r.Data()["actions"]), ",") == "cancel", string(r.Raw))
	// lunas lewat DOKU (palsu): bayar → transaksi lunas → notifikasi
	call(t, "POST", fmt.Sprintf("/api/v1/orders/%v/pay", oid), buyer, nil)
	payRef := scalar[string](t, "select reference_id::text from payments where order_id = ?", oid)
	fake.complete(payRef, 0)
	r = notify(t, payRef, "SUCCESS", dokuSecret)
	check(t, "PAID: stok 4 → 1, reserved 0, 1 riwayat sale", r.Status == 200 && scalar[int](t, "select stock from variants where id = ?", bsID) == 1 &&
		scalar[int](t, "select reserved from variants where id = ?", bsID) == 0 &&
		scalar[int](t, "select count(*) from stock_movements where order_id = ?", oid) == 1, r.Status)
	check(t, "status tidak boleh lompat (PAID → COMPLETED) → 409", call(t, "POST", fmt.Sprintf("/api/v1/admin/orders/%v/complete", oid), owner, nil).Status == 409)
	call(t, "POST", fmt.Sprintf("/api/v1/admin/orders/%v/process", oid), owner, nil)
	call(t, "POST", fmt.Sprintf("/api/v1/admin/orders/%v/ship", oid), owner, map[string]any{"courier": "jnt", "tracking_number": "JP0000000001"})
	r = call(t, "GET", fmt.Sprintf("/api/v1/orders/%v", oid), buyer, nil)
	check(t, "pembeli melihat pesanan SHIPPED + shipped_at", r.Status == 200 && r.Data()["status"] == "SHIPPED" && r.Data()["shipped_at"] != nil, r.Status)
	check(t, "daftar pesanan pembeli", len(call(t, "GET", "/api/v1/orders", buyer, nil).List()) == 1)
	check(t, "pembeli tidak bisa mengubah status → 403", call(t, "POST", fmt.Sprintf("/api/v1/admin/orders/%v/complete", oid), buyer, nil).Status == 403)

	r = call(t, "GET", fmt.Sprintf("/api/v1/admin/products/%d", bsProd), owner, nil)
	av := findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool { return uint(num(m["id"])) == bsID })
	check(t, "admin: stock 1, reserved 0, available 1", av != nil && num(av["stock"]) == 1 && num(av["reserved"]) == 0 && num(av["available"]) == 1, j(av))
	r = call(t, "GET", fmt.Sprintf("/api/v1/admin/inventory/movements?variant_id=%d", bsID), owner, nil)
	check(t, "riwayat stok: restock +4 lalu sale −3", len(r.List()) == 2 && num(r.List()[0].(map[string]any)["delta"]) == -3, string(r.Raw))
	call(t, "PATCH", fmt.Sprintf("/api/v1/admin/products/%d", bsProd), owner, map[string]any{"track_stock": false})
	r = call(t, "GET", "/api/v1/products/botol-spray", "", nil)
	bs = r.Data()["variants"].([]any)[0].(map[string]any)
	check(t, "track_stock dimatikan → selalu tersedia", bs["available"] == nil && bs["in_stock"] == true, j(bs))
	r = call(t, "DELETE", fmt.Sprintf("/api/v1/cart/items/%v", itemID), buyer, nil)
	check(t, "hapus item yang sudah tidak ada → 404", r.Status == 404, r.Status)
	check(t, "kosongkan keranjang", call(t, "DELETE", "/api/v1/cart", buyer, nil).Status == 200)
}

func TestScentOutOfStockSurvivesSeedAndMigration(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	sid := scalar[uint](t, "select id from scents where code = 'lavender'")
	r := call(t, "PATCH", fmt.Sprintf("/api/v1/admin/scents/%d", sid), owner, map[string]any{"out_of_stock": true})
	check(t, "tandai bibit Lavender habis", r.Status == 200 && r.Data()["out_of_stock"] == true, r.Status, string(r.Raw))
	if _, err := seeders.SeedCatalog(config.DB, seedData(t), seeders.SeedOptions{}); err != nil {
		t.Fatal(err)
	}
	check(t, "seed ulang: tanda bibit habis tetap, wangian tetap aktif",
		scalar[bool](t, "select out_of_stock and is_active from scents where id = ?", sid))
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	check(t, "setelah seed ulang Lavender masih tampil sebagai stok habis", r.Status == 200 && r.Data()["in_stock"] == false, r.Status)

	ctx := context.Background()
	sqlDB, err := config.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	p, err := migrations.NewProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	col := func() int {
		return scalar[int](t, "select count(*) from information_schema.columns where table_name = 'scents' and column_name = 'out_of_stock'")
	}
	check(t, "00006 terpasang: kolom out_of_stock ada", col() == 1)
	if _, err := p.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	check(t, "down: kolom hilang", col() == 0)
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, "up lagi: kolom kembali, tidak ada wangian yang bertanda habis", col() == 1 &&
		scalar[int](t, "select count(*) from scents where out_of_stock") == 0)
	resetData(t)
}

func TestSeedKeepsPerfumePricesSetByAdmin(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	sid := scalar[uint](t, "select id from scents where code = 'lavender'")
	size30 := scalar[uint](t, "select id from sizes where volume_ml = 30")
	variant := func(volume int, conc string) uint {
		return scalar[uint](t, "select v.id from variants v join sizes s on s.id = v.size_id where v.scent_id = ? and s.volume_ml = ? and v.concentration = ?", sid, volume, conc)
	}
	r := call(t, "PATCH", fmt.Sprintf("/api/v1/admin/scents/%d", sid), owner, map[string]any{"price_per_ml_murni": 3700, "price_per_ml_campur": 1900})
	check(t, "admin mengubah tarif Lavender", r.Status == 200, r.Status, string(r.Raw))
	r = call(t, "PATCH", fmt.Sprintf("/api/v1/admin/sizes/%d", size30), owner, map[string]any{"bottle_price": 6500})
	check(t, "admin mengubah harga botol 30 ml", r.Status == 200 && num(r.Data()["bottle_price"]) == 6500, r.Status, string(r.Raw))
	r = call(t, "PATCH", "/api/v1/admin/variants", owner, map[string]any{"variants": []map[string]any{{"id": variant(30, "campur"), "price": 51000}}})
	check(t, "admin mengisi harga khusus Lavender 30 ml campur", r.Status == 200, r.Status, string(r.Raw))
	emptied := scalar[int64](t, "select price_per_ml_murni from scents where code = '1000-bunga'")
	if err := exec(t, "update scents set price_per_ml_murni = null where code = '1000-bunga'"); err != nil {
		t.Fatal(err)
	}

	data := seedData(t)
	fromCSV, onlyInCSV := int64(48000), int64(199000)
	data.Variants = []seeders.PerfumeVariantRow{
		{Line: 1, ScentCode: "lavender", VolumeML: 30, Concentration: "campur", SpecialPrice: &fromCSV},
		{Line: 2, ScentCode: "lavender", VolumeML: 50, Concentration: "murni", SpecialPrice: &onlyInCSV},
	}
	rep, err := seeders.SeedCatalog(config.DB, data, seeders.SeedOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "seed ulang: tarif dari admin tetap",
		scalar[bool](t, "select price_per_ml_murni = 3700 and price_per_ml_campur = 1900 from scents where id = ?", sid))
	check(t, "seed ulang: harga botol dari admin tetap", scalar[int64](t, "select bottle_price from sizes where id = ?", size30) == 6500)
	check(t, "seed ulang: harga khusus dari admin tetap", scalar[int64](t, "select price from variants where id = ?", variant(30, "campur")) == 51000)
	check(t, "seed ulang: harga khusus CSV mengisi varian yang belum punya",
		scalar[int64](t, "select price from variants where id = ?", variant(50, "murni")) == onlyInCSV)
	check(t, "seed ulang: tarif yang kosong diisi lagi dari CSV", emptied > 0 &&
		scalar[int64](t, "select coalesce(price_per_ml_murni, 0) from scents where code = '1000-bunga'") == emptied, emptied)
	check(t, "laporan: 4 harga CSV yang berbeda tidak ditimpa", rep.PricesKept == 4, rep.PricesKept)
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	price := func(code string) float64 {
		return num(findVariant(r.Data()["variants"].([]any), func(m map[string]any) bool { return m["code"] == code })["price"])
	}
	check(t, "website: harga mengikuti tarif, harga botol, dan harga khusus dari admin",
		price("lavender-20-campur") == 1900*20+5000 && price("lavender-30-murni") == 3700*30+6500 && price("lavender-30-campur") == 51000, string(r.Raw))
}

func TestSeedKeepsTextsAndGeneralPricesSetByAdmin(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	product := func(code string) uint { return scalar[uint](t, "select id from products where code = ?", code) }
	path := func(code string) string { return fmt.Sprintf("/api/v1/admin/products/%d", product(code)) }
	texts := func(code string) string {
		return scalar[string](t, `select concat_ws('|', name, description, coalesce(inspired_by, '-'), coalesce(audience, '-'), occasions::text, note_primary, note_secondary)
			from products where code = ?`, code)
	}
	scentName := func(code string) string {
		return scalar[string](t, "select s.name from scents s join products p on p.id = s.product_id where p.code = ?", code)
	}
	edited := func(code string) bool {
		return scalar[bool](t, "select texts_edited_at is not null from products where code = ?", code)
	}
	fromCSV := texts("lavender")

	r := call(t, "PATCH", path("lavender"), owner, map[string]any{"name": "   "})
	check(t, "nama kosong ditolak", r.Status == 400, r.Status, string(r.Raw))
	r = call(t, "PATCH", path("lavender"), owner, map[string]any{"name": strings.Repeat("a", 101)})
	check(t, "nama parfum lebih dari 100 karakter ditolak", r.Status == 400, r.Status, string(r.Raw))
	r = call(t, "PATCH", path("lavender"), owner, map[string]any{"name": "Lavender", "audience": "unisex", "occasions": []string{"ibadah", "harian", "santai", "kantor"}})
	check(t, "simpan tanpa perubahan: tidak ditandai", r.Status == 200 && !edited("lavender") && r.Data()["texts_edited_at"] == nil, r.Status, string(r.Raw))

	r = call(t, "PATCH", path("lavender"), owner, map[string]any{
		"name": " Lavender Prancis ", "description": "Lavender yang lebih manis.", "inspired_by": " Contoh Wangi ",
		"audience": "wanita", "occasions": []string{"malam", "harian"}, "note_primary": "woody", "note_secondary": "musk"})
	check(t, "admin mengubah teks Lavender", r.Status == 200 && r.Data()["name"] == "Lavender Prancis" && r.Data()["inspired_by"] == "Contoh Wangi" &&
		r.Data()["texts_edited_at"] != nil && j(r.Data()["occasions"]) == `["harian","malam"]`, r.Status, string(r.Raw))
	fromAdmin := texts("lavender")
	check(t, "teks tersimpan", fromAdmin == `Lavender Prancis|Lavender yang lebih manis.|Contoh Wangi|wanita|["harian", "malam"]|woody|musk`, fromAdmin)
	check(t, "wangian yang namanya sama ikut berganti nama", scentName("lavender") == "Lavender Prancis", scentName("lavender"))
	r = call(t, "GET", "/api/v1/products/lavender", "", nil)
	check(t, "alamat halaman tetap, nama baru tampil", r.Status == 200 && r.Data()["name"] == "Lavender Prancis", r.Status)
	stamp := scalar[string](t, "select texts_edited_at::text from products where code = 'lavender'")
	r = call(t, "PATCH", path("lavender"), owner, map[string]any{"name": "Lavender Prancis", "audience": "wanita"})
	check(t, "simpan lagi tanpa perubahan: penanda tetap", r.Status == 200 &&
		scalar[string](t, "select texts_edited_at::text from products where code = 'lavender'") == stamp)

	r = call(t, "PATCH", path("aigner-black"), owner, map[string]any{"inspired_by": ""})
	check(t, "inspired_by kosong = dihapus", r.Status == 200 && r.Data()["inspired_by"] == nil &&
		scalar[bool](t, "select inspired_by is null from products where code = 'aigner-black'"), r.Status, string(r.Raw))
	r = call(t, "PATCH", path("aigner-black"), owner, map[string]any{"name": "Aigner Black Baru"})
	check(t, "wangian yang namanya berbeda tidak ikut berganti", r.Status == 200 && scentName("aigner-black") == "Black", scentName("aigner-black"))

	r = call(t, "PATCH", path("botol-spray"), owner, map[string]any{"name": "Botol spray kaca"})
	check(t, "admin mengubah nama produk umum", r.Status == 200 && edited("botol-spray"), r.Status, string(r.Raw))
	bottle := scalar[uint](t, "select id from variants where product_id = ?", product("botol-spray"))
	pouch := scalar[uint](t, "select id from variants where product_id = ?", product("kantong-kain-dacron"))
	r = call(t, "PATCH", "/api/v1/admin/variants", owner, map[string]any{"variants": []map[string]any{
		{"id": bottle, "price": 6500}, {"id": pouch, "is_active": false}}})
	check(t, "admin mengubah harga botol spray dan berhenti menjual kantong", r.Status == 200, r.Status, string(r.Raw))

	data := seedData(t)
	for i := range data.Scents {
		if data.Scents[i].GroupCode == "1000-bunga" {
			data.Scents[i].Group = "Seribu Bunga"
		}
	}
	rep, err := seeders.SeedCatalog(config.DB, data, seeders.SeedOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "seed ulang: teks Lavender dari admin tetap", texts("lavender") == fromAdmin && scentName("lavender") == "Lavender Prancis", texts("lavender"))
	check(t, "seed ulang: produk yang tidak disentuh admin mengikuti CSV",
		scalar[string](t, "select name from products where code = '1000-bunga'") == "Seribu Bunga" && !edited("1000-bunga"))
	check(t, "seed ulang: nama produk umum dari admin tetap", scalar[string](t, "select name from products where code = 'botol-spray'") == "Botol spray kaca")
	check(t, "seed ulang: harga produk umum dari admin tetap", scalar[int64](t, "select price from variants where id = ?", bottle) == 6500)
	check(t, "seed ulang: pilihan yang dimatikan admin tetap mati, harganya tetap",
		scalar[bool](t, "select not is_active and price = 1000 from variants where id = ?", pouch))
	check(t, "laporan: 3 produk teksnya dipertahankan, 1 harga tidak ditimpa",
		j(rep.TextsKept) == `["aigner-black","lavender","botol-spray"]` && rep.PricesKept == 1 && rep.TextsOverwritten == 0, j(rep.TextsKept), rep.PricesKept)

	rep, err = seeders.SeedCatalog(config.DB, seedData(t), seeders.SeedOptions{OverwriteTexts: true})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "-timpa-teks: Lavender kembali ke isi CSV dan tidak lagi ditandai",
		texts("lavender") == fromCSV && scentName("lavender") == "Lavender" && !edited("lavender"), texts("lavender"))
	check(t, "-timpa-teks: nama produk umum kembali, harganya tetap dari admin",
		scalar[string](t, "select name from products where code = 'botol-spray'") == "Botol spray" &&
			scalar[int64](t, "select price from variants where id = ?", bottle) == 6500)
	check(t, "laporan -timpa-teks: 3 produk ditimpa", rep.TextsOverwritten == 3 && len(rep.TextsKept) == 0, rep.TextsOverwritten, j(rep.TextsKept))

	ctx := context.Background()
	sqlDB, err := config.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	mig, err := migrations.NewProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	col := func() int {
		return scalar[int](t, "select count(*) from information_schema.columns where table_name = 'products' and column_name = 'texts_edited_at'")
	}
	if _, err := mig.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	check(t, "00007 down: kolom texts_edited_at hilang", col() == 0)
	if _, err := mig.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, "00007 up: kolom kembali", col() == 1)
	resetData(t)
}

func TestHTTPHardening(t *testing.T) {
	resetData(t)
	r := call(t, "GET", "/healthz", "", nil)
	check(t, "/healthz 200", r.Status == 200 && r.Body["status"] == "ok", r.Status)
	r = call(t, "GET", "/readyz", "", nil)
	check(t, "/readyz 200 (DB & Redis ok)", r.Status == 200 && r.Body["checks"].(map[string]any)["database"] == "ok", r.Status, string(r.Raw))
	r = call(t, "OPTIONS", "/api/v1/cart", "", nil, "Origin", frontendOrigin, "Access-Control-Request-Method", "GET", "Access-Control-Request-Headers", "authorization")
	check(t, "preflight CORS dari frontend → 204", r.Status == 204 && r.Header.Get("Access-Control-Allow-Origin") == frontendOrigin, r.Status, r.Header)
	r = call(t, "GET", "/api/v1/categories", "", nil, "Origin", "https://evil.test")
	check(t, "origin asing → 403 JSON", r.Status == 403 && r.Body["message"] != nil, r.Status)
	r = call(t, "GET", "/api/v1/categories", "", nil, "Origin", frontendOrigin)
	check(t, "GET lintas origin terdaftar → 200 + header CORS", r.Status == 200 && r.Header.Get("Access-Control-Allow-Origin") == frontendOrigin, r.Status)
	check(t, "header keamanan ada", r.Header.Get("X-Content-Type-Options") == "nosniff" && r.Header.Get("Cache-Control") == "no-store" && r.Header.Get("X-Request-ID") != "")
	check(t, "404 JSON", call(t, "GET", "/api/v1/tidak-ada", "", nil).Body["message"] != nil)
	check(t, "/docs (Swagger UI) aktif", call(t, "GET", "/docs", "", nil).Status == 200)
	check(t, "/docs/openapi.yaml", call(t, "GET", "/docs/openapi.yaml", "", nil).Status == 200)
}
