//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"backend/src/config"
	"backend/src/config/seeders"
)

func TestAdminAddsChoices(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	buyer := registerBuyer(t, "pembeli-pilihan@contoh.test")
	id := func(code string) uint { return scalar[uint](t, "select id from products where code = ?", code) }
	labels := func(code string) string {
		return scalar[string](t, "select string_agg(coalesce(label, '-'), '|' order by sort_order, id) from variants where product_id = ? and deleted_at is null", id(code))
	}
	add := func(token, code string, body map[string]any) resp {
		t.Helper()
		return call(t, "POST", fmt.Sprintf("/api/v1/admin/products/%d/variants", id(code)), token, body)
	}
	choice := func(label string, extra ...any) map[string]any {
		return with(map[string]any{"label": label, "price": 25000, "is_active": true, "stock": 7}, extra...)
	}
	publicLabels := func(slug string) []string {
		t.Helper()
		var out []string
		vs, _ := call(t, "GET", "/api/v1/products/"+slug, "", nil).Data()["variants"].([]any)
		for _, v := range vs {
			label, _ := v.(map[string]any)["label"].(string)
			out = append(out, label)
		}
		return out
	}

	before := labels("bacarat-altajh-parfum")
	r := add(owner, "bacarat-altajh-parfum", choice("  Vanila  "))
	check(t, "pilihan baru di barang yang pilihannya sudah bernama: 201, paling akhir, tanpa spasi", r.Status == 201 &&
		labels("bacarat-altajh-parfum") == before+"|Vanila", r.Status, r.Message(), labels("bacarat-altajh-parfum"))
	vanila := scalar[uint](t, "select id from variants where product_id = ? and label = 'Vanila'", id("bacarat-altajh-parfum"))
	check(t, "harga, status, dan stok awal tersimpan; stok tercatat sebagai initial oleh staf",
		scalar[string](t, "select concat_ws('|', stock, price, is_active::text) from variants where id = ?", vanila) == "7|25000|true" &&
			scalar[string](t, "select concat_ws('|', reason, delta, stock_after, (user_id is not null)::text) from stock_movements where variant_id = ? order by id desc limit 1", vanila) == "initial|7|7|true")
	check(t, "halaman produk publik langsung menampilkan pilihan baru", slices.Contains(publicLabels("bacarat-altajh-parfum"), "Vanila"), publicLabels("bacarat-altajh-parfum"))
	check(t, "nama yang sudah dipakai (besar kecil huruf tidak dibedakan): 409", add(owner, "bacarat-altajh-parfum", choice("vanila")).Status == 409)
	check(t, "existing_label untuk barang yang pilihannya sudah bernama: 400",
		add(owner, "bacarat-altajh-parfum", choice("Kopi", "existing_label", "Lama")).Status == 400)
	check(t, "pilihan dijual tanpa harga: 400", add(owner, "bacarat-altajh-parfum", without(choice("Kopi"), "price")).Status == 400)
	r = add(owner, "bacarat-altajh-parfum", map[string]any{"label": "Belum Dijual", "is_active": false})
	check(t, "pilihan yang belum dijual boleh tanpa harga dan tanpa stok", r.Status == 201 &&
		scalar[string](t, "select concat_ws('|', coalesce(price, 0), is_active::text, stock) from variants where product_id = ? and label = 'Belum Dijual'", id("bacarat-altajh-parfum")) == "0|false|0")
	check(t, "tanpa nama pilihan: 400", add(owner, "bacarat-altajh-parfum", choice("   ")).Status == 400)
	check(t, "produk parfum: 400", add(owner, "lavender", choice("Baru")).Status == 400)
	check(t, "produk yang tidak ada: 404", call(t, "POST", "/api/v1/admin/products/999999/variants", owner, choice("Baru")).Status == 404)
	check(t, "pembeli: 403", add(buyer, "bacarat-altajh-parfum", choice("Pembeli")).Status == 403)

	check(t, "barang dengan satu pilihan tanpa nama butuh existing_label: 400",
		add(owner, "botol-spray", choice("Plastik")).Status == 400 && labels("botol-spray") == "-")
	check(t, "existing_label sama dengan nama pilihan baru: 400",
		add(owner, "botol-spray", choice("Plastik", "existing_label", "plastik")).Status == 400 && labels("botol-spray") == "-")
	price := scalar[int64](t, "select price from variants where product_id = ?", id("botol-spray"))
	r = add(owner, "botol-spray", choice("Plastik", "existing_label", " Kaca "))
	check(t, "existing_label menamai pilihan lama, pilihan baru di belakangnya", r.Status == 201 && labels("botol-spray") == "Kaca|Plastik" &&
		scalar[int64](t, "select price from variants where product_id = ? and label = 'Kaca'", id("botol-spray")) == price, r.Message(), labels("botol-spray"))
	check(t, "menamai pilihan menandai teks produk diubah dari admin",
		scalar[bool](t, "select texts_edited_at is not null from products where code = 'botol-spray'"))
	check(t, "halaman produk publik menampilkan dua pilihan bernama", strings.Join(publicLabels("botol-spray"), "|") == "Kaca|Plastik", publicLabels("botol-spray"))

	rep, err := seeders.SeedCatalog(config.DB, seedData(t), seeders.SeedOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "seed lagi: nama pilihan dari admin tetap, tidak ada pilihan ganda, dan dilaporkan",
		labels("botol-spray") == "Kaca|Plastik" && slices.Contains(rep.TextsKept, "botol-spray"), labels("botol-spray"), j(rep.TextsKept))
	check(t, "seed lagi: pilihan tambahan di barang CSV tetap ada dan tetap dijual",
		strings.HasSuffix(labels("bacarat-altajh-parfum"), "|Vanila|Belum Dijual") &&
			scalar[bool](t, "select is_active from variants where id = ?", vanila), labels("bacarat-altajh-parfum"))

	if _, err := seeders.SeedCatalog(config.DB, seedData(t), seeders.SeedOptions{OverwriteTexts: true}); err != nil {
		t.Fatal(err)
	}
	check(t, "-timpa-teks: nama pilihan kembali seperti di CSV, pilihan tambahan tidak disentuh",
		labels("botol-spray") == "-|Plastik" && !scalar[bool](t, "select texts_edited_at is not null from products where code = 'botol-spray'"),
		labels("botol-spray"))
	resetData(t)
}
