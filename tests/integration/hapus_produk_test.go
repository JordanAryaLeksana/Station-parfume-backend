//go:build integration

package integration

import (
	"fmt"
	"slices"
	"testing"

	"backend/src/config"
	"backend/src/config/seeders"
)

func TestAdminRemovesProducts(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	buyer := registerBuyer(t, "pembeli-hapus@contoh.test")
	id := func(code string) uint { return scalar[uint](t, "select id from products where code = ?", code) }
	path := func(code string) string { return fmt.Sprintf("/api/v1/admin/products/%d", id(code)) }
	state := func(code string) string {
		return scalar[string](t, "select concat_ws('|', status, (removed_at is not null)::text) from products where code = ?", code)
	}
	seed := func(opts seeders.SeedOptions) *seeders.CatalogReport {
		t.Helper()
		rep, err := seeders.SeedCatalog(config.DB, seedData(t), opts)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	toBag := func() {
		t.Helper()
		lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
		if r := call(t, "POST", "/api/v1/cart/items", buyer, map[string]any{"variant_id": lav, "quantity": 1}); r.Status != 200 {
			t.Fatalf("keranjang: %d %s", r.Status, r.Raw)
		}
	}

	toBag()
	r := call(t, "POST", "/api/v1/orders", buyer, map[string]any{"delivery_method": "pickup", "recipient_name": "Pembeli", "recipient_phone": "081234567890"})
	if r.Status != 201 {
		t.Fatalf("pesanan: %d %s", r.Status, r.Raw)
	}
	orderNo := r.Data()["order_no"]
	toBag()

	check(t, "pembeli: 403", call(t, "DELETE", path("lavender"), buyer, nil).Status == 403 && state("lavender") == "active|false")
	check(t, "tanpa login: 401", call(t, "DELETE", path("lavender"), "", nil).Status == 401)
	check(t, "produk yang tidak ada: 404", call(t, "DELETE", "/api/v1/admin/products/999999", owner, nil).Status == 404)

	r = call(t, "DELETE", path("lavender"), owner, nil)
	check(t, "hapus parfum dari CSV: diarsipkan dan bertanda", r.Status == 200 && state("lavender") == "archived|true", r.Status, string(r.Raw))
	check(t, "halaman parfumnya hilang dari website", call(t, "GET", "/api/v1/products/lavender", "", nil).Status == 404)
	r = call(t, "GET", path("lavender"), owner, nil)
	check(t, "detail staf masih bisa dibaca, dengan removed_at", r.Status == 200 && r.Data()["removed_at"] != nil && r.Data()["status"] == "archived", r.Status)
	stamp := scalar[string](t, "select removed_at::text from products where code = 'lavender'")
	check(t, "hapus lagi: 200 tanpa perubahan", call(t, "DELETE", path("lavender"), owner, nil).Status == 200 &&
		scalar[string](t, "select removed_at::text from products where code = 'lavender'") == stamp)
	r = call(t, "GET", fmt.Sprintf("/api/v1/orders/%v", orderNo), buyer, nil)
	check(t, "pesanan yang menyebutnya tetap utuh", r.Status == 200 && len(asList(r.Data()["items"])) == 1, r.Status, string(r.Raw))
	r = call(t, "GET", "/api/v1/cart", buyer, nil)
	check(t, "tas yang masih berisi parfum itu tetap bisa dibuka", r.Status == 200, r.Status, string(r.Raw))
	r = call(t, "POST", "/api/v1/orders", buyer, map[string]any{"delivery_method": "pickup", "recipient_name": "Pembeli", "recipient_phone": "081234567890"})
	check(t, "parfum yang dihapus tidak bisa dipesan", r.Status >= 400 && r.Status < 500, r.Status, string(r.Raw))

	goodsCat := scalar[uint](t, "select category_id from products where code = 'botol-spray'")
	r = call(t, "DELETE", path("botol-spray"), owner, nil)
	check(t, "hapus barang dari CSV", r.Status == 200 && state("botol-spray") == "archived|true")
	r = call(t, "POST", "/api/v1/admin/products", owner, map[string]any{"kind": "general", "category_id": goodsCat, "name": "Botol spray", "status": "active",
		"variant": map[string]any{"price": 5000, "is_active": true, "stock": 1}})
	check(t, "nama barang yang dihapus tetap terpakai: 409", r.Status == 409, r.Status, string(r.Raw))
	r = call(t, "POST", "/api/v1/admin/products", owner, map[string]any{"kind": "general", "category_id": goodsCat, "name": "Tutup Botol", "status": "active",
		"variant": map[string]any{"price": 500, "is_active": true, "stock": 3}})
	check(t, "barang buatan admin", r.Status == 201)
	check(t, "hapus barang buatan admin", call(t, "DELETE", path("tutup-botol"), owner, nil).Status == 200 && state("tutup-botol") == "archived|true")

	rep := seed(seeders.SeedOptions{})
	slices.Sort(rep.Removed)
	check(t, "seed lagi: yang dihapus tetap terhapus walaupun barisnya masih di CSV, dan disebut di laporan",
		state("lavender") == "archived|true" && state("botol-spray") == "archived|true" && state("tutup-botol") == "archived|true" &&
			j(rep.Removed) == `["botol-spray","lavender"]`, j(rep.Removed))
	check(t, "seed lagi: wangian parfum yang dihapus tidak disentuh",
		scalar[bool](t, "select bool_and(is_active) from scents where product_id = ?", id("lavender")))
	check(t, "produk lain tetap tampil", call(t, "GET", "/api/v1/products/bacarat-altajh-parfum", "", nil).Status == 200)

	r = call(t, "PATCH", path("botol-spray"), owner, map[string]any{"status": "archived"})
	check(t, "PATCH status archived tidak mengembalikannya", r.Status == 200 && state("botol-spray") == "archived|true")
	r = call(t, "PATCH", path("lavender"), owner, map[string]any{"status": "draft"})
	check(t, "PATCH status draft mengembalikan produk yang dihapus", r.Status == 200 && state("lavender") == "draft|false", r.Status, string(r.Raw))
	rep = seed(seeders.SeedOptions{})
	check(t, "setelah dikembalikan, seed mengikuti CSV lagi", state("lavender") == "active|false" && !slices.Contains(rep.Removed, "lavender") &&
		call(t, "GET", "/api/v1/products/lavender", "", nil).Status == 200, state("lavender"), j(rep.Removed))
	resetData(t)
}
