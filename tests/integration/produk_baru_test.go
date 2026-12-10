//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"backend/migrations"
	"backend/src/config"
	"backend/src/config/seeders"
)

func insertScentRow(rows []seeders.ScentRow, row seeders.ScentRow) []seeders.ScentRow {
	i := sort.Search(len(rows), func(i int) bool { return strings.ToLower(rows[i].Group) > strings.ToLower(row.Group) })
	return slices.Insert(slices.Clone(rows), i, row)
}

func TestAdminCreatesProducts(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	perfumeCat := scalar[uint](t, "select category_id from products where code = 'lavender'")
	goodsCat := scalar[uint](t, "select category_id from products where code = 'botol-spray'")
	count := func() int { return scalar[int](t, "select count(*) from products") }
	state := func(code string) string {
		return scalar[string](t, "select concat_ws('|', status, seed_managed::text, (texts_edited_at is not null)::text) from products where code = ?", code)
	}
	sortOrder := func(code string) int { return scalar[int](t, "select sort_order from products where code = ?", code) }
	perfumeNames := func() []string {
		t.Helper()
		var names []string
		for _, c := range call(t, "GET", "/api/v1/products?kind=perfume", "", nil).List() {
			name, _ := c.(map[string]any)["name"].(string)
			names = append(names, strings.ToLower(name))
		}
		return names
	}
	adminCodes := func(kind string) []string {
		t.Helper()
		var codes []string
		for _, p := range call(t, "GET", "/api/v1/admin/products", owner, nil).List() {
			if m := p.(map[string]any); m["kind"] == kind && m["status"] != "archived" {
				codes = append(codes, m["code"].(string))
			}
		}
		return codes
	}
	perfume := func(name string, extra ...any) map[string]any {
		return with(map[string]any{"kind": "perfume", "category_id": perfumeCat, "name": name, "grade": "regular",
			"note_primary": "floral", "note_secondary": "musk", "status": "active",
			"scent": map[string]any{"price_per_ml_murni": 3000, "price_per_ml_campur": 1500}}, extra...)
	}
	create := func(token string, body map[string]any) resp {
		t.Helper()
		return call(t, "POST", "/api/v1/admin/products", token, body)
	}
	seed := func(data seeders.CatalogData) *seeders.CatalogReport {
		t.Helper()
		rep, err := seeders.SeedCatalog(config.DB, data, seeders.SeedOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}

	check(t, "semua produk dari seed bertanda seed_managed", scalar[int](t, "select count(*) from products where not seed_managed") == 0)
	check(t, "daftar parfum publik urut abjad", sort.StringsAreSorted(perfumeNames()))

	r := create(owner, perfume("  Melati Putih  ", "inspired_by", " Contoh Wangi ", "audience", "wanita",
		"occasions", []string{"harian", "acara"}, "description", "Melati yang lembut."))
	d := r.Data()
	melati := num(d["id"])
	scents := asList(d["scents"])
	check(t, "parfum baru sekali kirim → 201, kode dari nama, bukan milik seeder", r.Status == 201 && d["name"] == "Melati Putih" &&
		d["code"] == "melati-putih" && d["slug"] == "melati-putih" && d["status"] == "active" && d["seed_managed"] == false &&
		d["texts_edited_at"] != nil && d["inspired_by"] == "Contoh Wangi" && d["audience"] == "wanita" && d["track_stock"] == false,
		r.Status, string(r.Raw))
	if len(scents) != 1 {
		t.Fatalf("wangian pertama tidak dibuat: %s", r.Raw)
	}
	scent := scents[0].(map[string]any)
	check(t, "wangian pertama: nama dan kode sama dengan produknya, 6 kombinasi", scent["name"] == "Melati Putih" && scent["code"] == "melati-putih" &&
		scent["is_active"] == true && len(asList(d["variants"])) == 6, j(scent))
	v30 := adminVariant(t, d, 30, "murni")
	check(t, "harga dari rumus (3.000 × 30 + 5.000) dan langsung bisa dijual", num(v30["list_price"]) == 95000 && v30["sellable"] == true &&
		v30["code"] == "melati-putih-30-murni", j(v30))
	r = call(t, "GET", "/api/v1/products/melati-putih", "", nil)
	check(t, "parfum baru tampil di website dengan 6 varian", r.Status == 200 && len(asList(r.Data()["variants"])) == 6 &&
		r.Data()["in_stock"] == true && r.Data()["inspired_by"] == "Contoh Wangi", r.Status, string(r.Raw))
	names := perfumeNames()
	check(t, "daftar publik tetap urut abjad dan memuat parfum baru", sort.StringsAreSorted(names) && slices.Contains(names, "melati putih"), j(names))

	r = create(owner, perfume("Melati Lembut"))
	check(t, "parfum kedua di celah yang sama → 201", r.Status == 201 && r.Data()["code"] == "melati-lembut", r.Status, string(r.Raw))
	r = create(owner, perfume("000 Uji"))
	check(t, "parfum yang namanya paling awal → 201, urutan sebelum semua parfum CSV", r.Status == 201 && sortOrder("000-uji") == -1, r.Status, sortOrder("000-uji"))
	codes := adminCodes("perfume")
	check(t, "daftar admin: 000 Uji paling atas, Melati Lembut tepat sebelum Melati Putih", codes[0] == "000-uji" &&
		slices.Index(codes, "melati-lembut")+1 == slices.Index(codes, "melati-putih"), j(codes))
	check(t, "daftar publik urut abjad dengan tiga parfum baru", sort.StringsAreSorted(perfumeNames()))

	made := count()
	r = create(owner, perfume("melati  PUTIH!"))
	check(t, "nama yang menghasilkan alamat yang sama → 409", r.Status == 409 && strings.Contains(r.Message(), "melati-putih"), r.Status, string(r.Raw))
	r = create(owner, perfume("Melati Putih", "grade", "exclusive"))
	check(t, "versi Exclusive dari nama yang sudah ada → alamat berakhiran -exclusive", r.Status == 201 &&
		r.Data()["code"] == "melati-putih-exclusive" && r.Data()["name"] == "Melati Putih" && r.Data()["grade"] == "exclusive", r.Status, string(r.Raw))
	r = create(owner, perfume("Melati Putih", "grade", "exclusive"))
	check(t, "Exclusive yang sama dua kali → 409", r.Status == 409, r.Status, string(r.Raw))
	for name, body := range map[string]map[string]any{
		"dua aroma yang sama":                 perfume("Uji Sama", "note_secondary", "floral"),
		"nama parfum lebih dari 100 karakter": perfume(strings.Repeat("a", 101)),
		"nama tanpa huruf atau angka":         perfume("!!!"),
		"parfum dengan variant":               perfume("Uji Variant", "variant", map[string]any{"price": 1000, "is_active": true}),
		"kategori tidak ada":                  perfume("Uji Kategori", "category_id", 9999),
		"tarif nol":                           perfume("Uji Tarif", "scent", map[string]any{"price_per_ml_murni": 0}),
		"produk umum dengan scent":            {"kind": "general", "category_id": goodsCat, "name": "Uji Scent", "scent": map[string]any{"price_per_ml_murni": 1000}},
		"pilihan dijual tanpa harga":          {"kind": "general", "category_id": goodsCat, "name": "Uji Harga", "variant": map[string]any{"is_active": true}},
		"stok awal negatif":                   {"kind": "general", "category_id": goodsCat, "name": "Uji Stok", "variant": map[string]any{"price": 1000, "is_active": true, "stock": -1}},
	} {
		r := create(owner, body)
		check(t, name+" → 400", r.Status == 400, r.Status, string(r.Raw))
	}
	check(t, "yang ditolak tidak meninggalkan produk, wangian, atau varian", count() == made+1 &&
		scalar[int](t, "select count(*) from products where code like 'uji-%'") == 0)

	r = create(owner, without(perfume("Kenanga"), "status"))
	kenanga := fmt.Sprintf("/api/v1/admin/products/%v", r.Data()["id"])
	check(t, "tanpa status → draft, belum tampil di website", r.Status == 201 && r.Data()["status"] == "draft" &&
		call(t, "GET", "/api/v1/products/kenanga", "", nil).Status == 404, r.Status, string(r.Raw))
	r = call(t, "PATCH", kenanga, owner, map[string]any{"status": "active"})
	check(t, "tampilkan → tampil di website", r.Status == 200 && call(t, "GET", "/api/v1/products/kenanga", "", nil).Status == 200, r.Status)
	r = call(t, "PATCH", kenanga, owner, map[string]any{"status": "draft"})
	check(t, "sembunyikan → hilang dari website", r.Status == 200 && call(t, "GET", "/api/v1/products/kenanga", "", nil).Status == 404, r.Status)

	r = create(owner, map[string]any{"kind": "general", "category_id": goodsCat, "name": "Botol Roll On 10 ml", "status": "active",
		"variant": map[string]any{"price": 8000, "is_active": true, "stock": 12}})
	d = r.Data()
	choices := asList(d["variants"])
	if r.Status != 201 || len(choices) != 1 {
		t.Fatalf("barang baru: %d %s", r.Status, r.Raw)
	}
	choice := choices[0].(map[string]any)
	check(t, "barang baru sekali kirim → 201 dengan pilihan pertama, harga, dan stok awal", d["code"] == "botol-roll-on-10-ml" &&
		d["seed_managed"] == false && d["track_stock"] == true && d["texts_edited_at"] != nil && choice["code"] == "botol-roll-on-10-ml" &&
		num(choice["price"]) == 8000 && choice["is_active"] == true && num(choice["stock"]) == 12 && num(choice["available"]) == 12 &&
		choice["sellable"] == true, string(r.Raw))
	check(t, "stok awal tercatat di riwayat stok atas nama staf", scalar[string](t,
		"select concat_ws('|', reason, delta, stock_after, (user_id is not null)::text) from stock_movements where variant_id = ?", choice["id"]) == "initial|12|12|true")
	r = call(t, "GET", "/api/v1/products/botol-roll-on-10-ml", "", nil)
	check(t, "barang baru tampil di website dan bisa dibeli", r.Status == 200 && r.Data()["in_stock"] == true && num(r.Data()["price_min"]) == 8000, r.Status, string(r.Raw))
	codes = adminCodes("general")
	check(t, "barang baru di urutan terakhir", codes[len(codes)-1] == "botol-roll-on-10-ml", j(codes))
	r = call(t, "POST", fmt.Sprintf("/api/v1/admin/products/%v/variants", d["id"]), owner, map[string]any{"label": "Isi 3", "existing_label": "Isi 1", "price": 21000, "is_active": true, "stock": 4})
	second := findVariant(asList(r.Data()["variants"]), func(m map[string]any) bool { return m["label"] == "Isi 3" })
	check(t, "pilihan kedua dengan stok awal", r.Status == 201 && second != nil && num(second["stock"]) == 4, r.Status, string(r.Raw))

	r = create(owner, map[string]any{"kind": "general", "category_id": goodsCat, "name": "Tutup Botol", "status": "active",
		"variant": map[string]any{"price": 500, "is_active": true, "stock": 0}})
	lid := asList(r.Data()["variants"])[0].(map[string]any)
	check(t, "stok awal 0 → tanpa catatan riwayat", r.Status == 201 && num(lid["stock"]) == 0 &&
		scalar[int](t, "select count(*) from stock_movements where variant_id = ?", lid["id"]) == 0, r.Status, string(r.Raw))
	long := "Reed Diffuser Pengharum Ruangan Aromaterapi Wangi Tahan Lama Isi Ulang Seratus Mili"
	r = create(owner, map[string]any{"kind": "general", "category_id": goodsCat, "name": long, "status": "active",
		"variant": map[string]any{"price": 45000, "is_active": true, "stock": 1}})
	code, _ := r.Data()["code"].(string)
	check(t, "nama panjang → alamat dipotong jadi paling panjang 60 karakter", r.Status == 201 && r.Data()["name"] == long && len(code) <= 60 && len(code) > 50 &&
		!strings.HasSuffix(code, "-") && strings.HasPrefix("reed-diffuser-pengharum-ruangan-aromaterapi-wangi-tahan-lama-isi-ulang-seratus-mili", code), code)

	admin := staffToken(t, owner, "admin")
	r = create(admin, perfume("Cempaka"))
	check(t, "admin juga boleh membuat produk", r.Status == 201, r.Status, string(r.Raw))
	r = create(registerBuyer(t, "pembeli-produk@test.local"), perfume("Sedap Malam"))
	check(t, "pembeli tidak boleh membuat produk", r.Status == 403, r.Status)

	rep := seed(seedData(t))
	check(t, "seed ulang: produk buatan admin tidak diarsipkan dan tidak diambil alih", rep.Archived == 0 && len(rep.Adopted) == 0 &&
		state("melati-putih") == "active|false|true" && state("kenanga") == "draft|false|true" &&
		state("botol-roll-on-10-ml") == "active|false|true" && scalar[bool](t, "select is_active from scents where code = 'melati-putih'"),
		rep.Archived, j(rep.Adopted), state("melati-putih"), state("kenanga"))
	check(t, "seed ulang: parfum buatan admin masih tampil di website", call(t, "GET", "/api/v1/products/melati-putih", "", nil).Status == 200)

	front := *scentRow(t, seedData(t), "lavender")
	front.GroupCode, front.Code, front.Group, front.Name = "0-baru", "0-baru", "0 Baru", "0 Baru"
	data := seedData(t)
	data.Scents = insertScentRow(data.Scents, front)
	before := sortOrder("melati-putih")
	seed(data)
	check(t, "CSV bertambah satu baris di depan: parfum buatan admin ikut bergeser", sortOrder("000-uji") == 0 && sortOrder("melati-putih") == before+1,
		sortOrder("000-uji"), before, sortOrder("melati-putih"))
	names = perfumeNames()
	check(t, "daftar publik tetap urut abjad setelah CSV berubah", sort.StringsAreSorted(names) && slices.Contains(names, "0 baru") &&
		slices.Index(names, "0 baru")+1 == slices.Index(names, "000 uji"), j(names[:4]))

	row := *scentRow(t, seedData(t), "lavender")
	row.GroupCode, row.Code, row.Group, row.Name = "melati-putih", "melati-putih", "Melati Wangi", "Melati Wangi"
	csvRate := int64(9000)
	row.RateMurni = &csvRate
	data = seedData(t)
	data.Scents = insertScentRow(data.Scents, row)
	data.General = append(data.General, seeders.GeneralRow{Line: 999, ProductCode: "botol-roll-on-10-ml", ProductName: "Botol roll on",
		Category: scalar[string](t, "select name from categories where id = ?", goodsCat), Price: &csvRate})
	rep = seed(data)
	check(t, "kode ditulis di CSV: seeder mengambil alih produknya", j(rep.Adopted) == `["melati-putih","botol-roll-on-10-ml"]` &&
		state("melati-putih") == "active|true|true" && state("botol-roll-on-10-ml") == "active|true|true", j(rep.Adopted), state("melati-putih"))
	check(t, "diambil alih: nama, wangian, dan tarif dari admin tetap", slices.Contains(rep.TextsKept, "melati-putih") &&
		scalar[string](t, "select name from products where code = 'melati-putih'") == "Melati Putih" &&
		scalar[string](t, "select concat_ws('|', count(*), min(name), min(price_per_ml_murni), bool_and(is_active)::text) from scents where product_id = ?", melati) == "1|Melati Putih|3000|true",
		j(rep.TextsKept))
	check(t, "diambil alih: nama dan harga barang dari admin tetap, pilihannya tidak bertambah",
		scalar[string](t, "select name from products where code = 'botol-roll-on-10-ml'") == "Botol Roll On 10 ml" &&
			scalar[string](t, "select concat_ws('|', count(*), min(price)) from variants where product_id = ?", d["id"]) == "2|8000")
	check(t, "parfum buatan admin lain tetap bukan milik seeder", state("melati-lembut") == "active|false|true")
	rep = seed(seedData(t))
	check(t, "setelah diambil alih, baris yang hilang dari CSV mengarsipkan parfumnya", strings.HasPrefix(state("melati-putih"), "archived|true") &&
		!scalar[bool](t, "select is_active from scents where code = 'melati-putih'") && state("melati-lembut") == "active|false|true" &&
		call(t, "GET", "/api/v1/products/melati-putih", "", nil).Status == 404, state("melati-putih"), rep.Archived)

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
		return scalar[int](t, "select count(*) from information_schema.columns where table_name = 'products' and column_name = 'seed_managed'")
	}
	check(t, "00008 terpasang: kolom seed_managed ada", col() == 1)
	if _, err := mig.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	check(t, "00008 down: kolom seed_managed hilang", col() == 0)
	if _, err := mig.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, "00008 up: kolom kembali, semua produk bertanda milik seeder", col() == 1 &&
		scalar[int](t, "select count(*) from products where not seed_managed") == 0)
	resetData(t)
}
