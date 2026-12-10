// Command seed menjalankan seeder di src/config/seeders (kategori, ukuran,
// wangian, harga, produk umum dari CSV di folder seed/), atau membuat akun
// owner dari env kalau pakai -admin.
//
// Koneksi dari env yang sama dengan server (DATABASE_URL, atau DB_HOST/DB_PORT/
// DB_USER/DB_PASSWORD/DB_NAME; .env dibaca kalau ada), atau flag -dsn. Database
// harus sudah dimigrasi (go run ./cmd/migrate up).
//
//	go run ./seed -dry-run        # cek dulu, semua di-rollback
//	go run ./seed                 # simpan
//	go run ./seed -timpa-teks     # teks produk dari CSV menimpa yang diubah dari halaman admin
//	go run ./seed -admin          # HANYA buat akun owner dari ADMIN_NAME/ADMIN_EMAIL/ADMIN_PASSWORD
//
// Lihat seed/README.md untuk format CSV.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"backend/migrations"
	"backend/src/config"
	"backend/src/config/seeders"
)

func main() {
	if _, err := config.LoadDotEnv(".env"); err != nil { // khusus dev
		log.Fatal(err)
	}
	dir := flag.String("dir", "seed", "folder berisi categories.csv, sizes.csv, wangian.csv, varian_parfum.csv, produk_umum.csv")
	dsn := flag.String("dsn", "", "DSN PostgreSQL (default: dari env, sama seperti server)")
	dryRun := flag.Bool("dry-run", false, "jalankan semua lalu rollback (tidak ada yang tersimpan)")
	overwriteTexts := flag.Bool("timpa-teks", false, "teks produk (nama, deskripsi, inspired by, label aroma, untuk, cocok untuk) dari CSV menimpa yang sudah diubah dari halaman admin")
	withAdmin := flag.Bool("admin", false, "hanya buat akun owner (staf dengan semua akses) dari env ADMIN_NAME, ADMIN_EMAIL, ADMIN_PASSWORD (katalog dilewati)")
	flag.Parse()
	if err := checkArgs(flag.Args()); err != nil {
		log.Fatal(err)
	}

	if *dsn == "" {
		v, err := config.DatabaseDSN()
		if err != nil {
			log.Fatal(err)
		}
		*dsn = v
	}
	db, err := config.OpenDatabase(*dsn)
	if err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = migrations.CheckUpToDate(ctx, sqlDB)
	cancel()
	if err != nil && !errors.Is(err, migrations.ErrDBNewer) {
		log.Fatalf("%v — jalankan dulu: go run ./cmd/migrate up", err)
	}

	// -admin: hanya buat admin, CSV katalog tidak dibaca (jadi tetap bisa
	// dijalankan walaupun catalog.csv masih berisi TODO).
	if *withAdmin {
		if *dryRun {
			fmt.Println("dry run: admin tidak dibuat")
			return
		}
		created, err := seeders.SeedAdmin(db)
		switch {
		case err != nil:
			log.Fatalf("seed admin: %v", err)
		case created:
			fmt.Println("owner: dibuat")
		default:
			fmt.Println("owner: email sudah terdaftar, dilewati")
		}
		return
	}

	var data seeders.CatalogData
	if data.Categories, err = load(*dir, "categories.csv", seeders.LoadCategories); err != nil {
		log.Fatal(err)
	}
	if data.Sizes, err = load(*dir, "sizes.csv", seeders.LoadSizes); err != nil {
		log.Fatal(err)
	}
	if data.Scents, err = load(*dir, "wangian.csv", seeders.LoadScents); err != nil {
		log.Fatal(err)
	}
	brands, err := load(*dir, seeders.InspiredByFile, seeders.LoadInspiredBy)
	if err != nil {
		log.Fatal(err)
	}
	if brands == nil && (len(data.Scents) == 0 || data.Scents[0].InspiredBy == nil) {
		fmt.Println("inspired_by di database tidak diubah")
	}
	if err := seeders.ApplyInspiredBy(data.Scents, brands); err != nil {
		log.Fatal(err)
	}
	if data.Variants, err = load(*dir, "varian_parfum.csv", seeders.LoadPerfumeVariants); err != nil {
		log.Fatal(err)
	}
	if data.General, err = load(*dir, "produk_umum.csv", seeders.LoadGeneralProducts); err != nil {
		log.Fatal(err)
	}
	if data.Renames, err = load(*dir, seeders.RenameFile, seeders.LoadRenames); err != nil {
		log.Fatal(err)
	}
	if err := seeders.CheckRenames(data.Renames, data.Scents, data.General); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("CSV OK: %d kategori, %d ukuran, %d wangian, %d inspired_by internal, %d pengecualian varian parfum, %d baris produk umum, %d ganti nama\n",
		len(data.Categories), len(data.Sizes), len(data.Scents), len(brands), len(data.Variants), len(data.General), len(data.Renames))

	rep, err := seeders.SeedCatalog(db, data, seeders.SeedOptions{DryRun: *dryRun, OverwriteTexts: *overwriteTexts})
	if rep != nil {
		fmt.Printf("ganti nama: %d\nkategori : %v\nukuran   : %v\nproduk   : %v\nwangian  : %v\nvarian   : %v\n"+
			"harga khusus/status diterapkan: %d baris, stok berubah: %d varian, dinonaktifkan: %d\n",
			rep.Renamed, rep.Categories, rep.Sizes, rep.Products, rep.Scents, rep.Variants, rep.PricesApplied, rep.StockChanged, rep.Archived)
		if rep.PricesKept > 0 {
			fmt.Printf("CATATAN: %d harga di CSV berbeda dari database dan tidak ditimpa (tarif per ml, harga botol, harga khusus, dan harga produk umum diatur dari halaman admin).\n", rep.PricesKept)
		}
		if n := len(rep.TextsKept); n > 0 {
			fmt.Printf("CATATAN: teks atau nama pilihan %d produk di CSV berbeda dari database dan tidak ditimpa, karena sudah diubah dari halaman admin: %s. Pakai -timpa-teks untuk memaksa isi CSV.\n", n, someCodes(rep.TextsKept))
		}
		if n := len(rep.Removed); n > 0 {
			fmt.Printf("CATATAN: %d produk di CSV sudah dihapus dari halaman admin, jadi tidak dimunculkan lagi: %s. Hapus barisnya dari CSV kalau memang tidak dijual lagi.\n", n, someCodes(rep.Removed))
		}
		if rep.TextsOverwritten > 0 {
			fmt.Printf("CATATAN: teks %d produk yang pernah diubah dari halaman admin sekarang mengikuti CSV lagi (-timpa-teks).\n", rep.TextsOverwritten)
		}
		if n := len(rep.Adopted); n > 0 {
			fmt.Printf("CATATAN: %d produk yang dibuat dari halaman admin sekarang ada di CSV, jadi mulai sekarang tampil atau tidaknya, kategori, dan urutannya mengikuti CSV: %s. Teks dan harganya tetap yang dari halaman admin.\n", n, strings.Join(rep.Adopted, ", "))
		}
		if rep.Unpriced > 0 {
			fmt.Printf("PERINGATAN: %d wangian/produk belum punya tarif atau harga (tidak tampil di website).\n", rep.Unpriced)
		}
	}
	switch {
	case errors.Is(err, seeders.ErrDryRun):
		fmt.Println("DRY RUN: tidak ada yang disimpan.")
	case err != nil:
		log.Fatalf("seed gagal, semua di-rollback: %v", err)
	default:
		fmt.Println("Seed selesai.")
	}
}

func someCodes(codes []string) string {
	shown := codes[:min(len(codes), 10)]
	if len(codes) > len(shown) {
		return fmt.Sprintf("%s, dan %d lainnya", strings.Join(shown, ", "), len(codes)-len(shown))
	}
	return strings.Join(shown, ", ")
}

// load membaca satu CSV; file yang tidak ada dilewati (dianggap kosong).
func load[T any](dir, name string, parse func(io.Reader) ([]T, error)) ([]T, error) {
	f, err := os.Open(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Printf("lewati %s (tidak ada)\n", name)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parse(f)
}

// checkArgs: seed hanya menerima flag. Kata lepas (mis. "go run ./seed admin"
// tanpa tanda minus) dulu diam-diam diabaikan lalu seed katalog berjalan.
func checkArgs(args []string) error {
	if len(args) == 0 {
		return nil
	}
	hint := ""
	switch strings.TrimLeft(args[0], "-") {
	case "admin", "dry-run", "dir", "dsn", "timpa-teks":
		hint = fmt.Sprintf(" — maksud Anda -%s?", strings.TrimLeft(args[0], "-"))
	}
	return fmt.Errorf("argumen tidak dikenal: %q%s (pemakaian: go run ./seed [-dry-run] [-timpa-teks] [-admin] [-dir DIR] [-dsn DSN])", args[0], hint)
}
