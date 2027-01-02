# Seed katalog (schema v3)

Seeder mengisi katalog dari file CSV di folder ini. Semua file bisa dibuka dan diisi lewat **Excel / Google Sheets** (simpan sebagai CSV). Kode seeder ada di [`src/config/seeders/`](../src/config/seeders/); [`main.go`](main.go) di folder ini adalah titik masuknya.

## Rumus harga parfum

Harga parfum **tidak diketik per varian**, tapi dihitung:

```
harga = tarif per ml wangian × ukuran ml + harga botol ukuran

Bibit  = Murni   → tarif_murni
Parfum = Campur  → tarif_campur

Lavender 30 ml Murni  = 3.000 × 30 + 5.000 = Rp95.000
Lavender 30 ml Campur = 1.500 × 30 + 5.000 = Rp50.000
Parfum Exclusive tarif 4.000/ml, 50 ml Murni = 4.000 × 50 + 5.000 = Rp205.000
```

Harga khusus per varian (promo, ukuran spesial) opsional di `varian_parfum.csv` → mengalahkan rumus.

**Harga parfum diatur dari admin**, bukan dari CSV: tarif per ml (halaman `/admin/produk`), harga botol (`PATCH /admin/sizes/:id`), dan harga khusus (`PATCH /admin/variants`). CSV hanya mengisi harga yang masih kosong: tarif wangian baru atau yang tarifnya belum ada, harga botol ukuran baru, dan harga khusus varian yang belum punya. Harga yang sudah ada di database tidak pernah ditimpa seeder. Kalau isi CSV berbeda dari database, seeder menyebut jumlahnya di akhir (`CATATAN: n harga di CSV berbeda dari database dan tidak ditimpa`). Harga produk umum sama: kolom `harga` di `produk_umum.csv` hanya mengisi pilihan yang belum punya harga, lalu harga diubah dari halaman `/admin/produk/barang`.

**Teks yang diubah dari admin tidak ditimpa.** Produk yang nama, deskripsi, Inspired by, label aroma, untuk, atau cocok untuk-nya diubah dari halaman `/admin/produk` ditandai (`products.texts_edited_at`). Seeder melewati teks produk itu, juga nama wangiannya, dan menyebut produk yang isinya berbeda dari CSV di akhir (`CATATAN: teks atau nama pilihan n produk di CSV berbeda dari database dan tidak ditimpa`). Produk yang belum pernah diubah dari admin tetap mengikuti CSV. `go run ./seed -timpa-teks` memaksa isi CSV untuk semua produk dan menghapus tandanya.

**Produk yang dihapus dari admin tidak muncul lagi.** Parfum atau barang yang dihapus dari halaman `/admin/produk` atau `/admin/produk/barang` diarsipkan dan bertanda `products.removed_at`. Seeder melewati produk itu, juga wangian, ukuran, dan baris `varian_parfum.csv`-nya, walaupun barisnya masih ada di CSV, dan menyebutnya di akhir (`CATATAN: n produk di CSV sudah dihapus dari halaman admin, jadi tidak dimunculkan lagi`). Hapus barisnya dari CSV kalau produk itu memang tidak dijual lagi. Untuk menghidupkannya lagi, kosongkan tandanya di database (`UPDATE products SET removed_at = NULL WHERE code = '<kode>';`) lalu jalankan seed, atau kirim `PATCH /admin/products/:id` dengan `status`.

**Pilihan barang dari admin tetap ada.** Pilihan yang ditambahkan dari halaman `/admin/produk/barang` ke barang dari CSV tidak dinonaktifkan seeder (pilihan produk umum yang tidak ada di CSV memang tidak pernah disentuh) dan tetap paling akhir, karena urutan pilihan dari CSV dinomori per produk. Barang yang tadinya hanya punya satu pilihan tanpa nama mendapat nama untuk pilihan itu saat pilihan kedua ditambahkan. Produknya lalu bertanda `texts_edited_at`, jadi seed berikutnya tidak mengosongkan nama itu dan tidak membuat pilihan kembar: baris CSV berlabel kosong dicocokkan dengan pilihan tanpa nama atau dengan kode produknya. `-timpa-teks` mengembalikan nama itu seperti di CSV (kosong).

**Produk yang dibuat dari admin tidak disentuh.** Parfum atau barang yang ditambahkan dari halaman `/admin/produk` tidak ada di CSV dan bertanda `products.seed_managed = false`. Seeder tidak mengarsipkannya, tidak menonaktifkan wangiannya, dan tidak mengubah teks atau harganya; ia hanya menghitung ulang urutan abjad parfum itu di antara parfum dari CSV. Tampil atau tidaknya diatur dari halaman admin.

Untuk menjadikan produk seperti itu milik CSV (misalnya supaya posternya bisa dibuat, karena skrip poster membaca nama dari `wangian.csv`), tulis barisnya di CSV dengan kode yang sama: untuk parfum `group_code` dan `code` sama dengan alamat halamannya (`/produk/melati-putih` → `melati-putih`), untuk barang `product_code` sama dengan alamat halamannya dan `label` kosong. Seed berikutnya mengambil alih produk itu dan mencetak `CATATAN: n produk yang dibuat dari halaman admin sekarang ada di CSV`. Sejak itu `aktif`, kategori, grade, dan urutannya mengikuti CSV, dan halaman admin tidak lagi menawarkan tombol sembunyikan untuknya. Teks dan harganya tetap yang dari admin (aturan di atas), dan baris yang nanti dihapus dari CSV mengarsipkannya seperti produk CSV lain.

**Stok parfum tidak dihitung** (diracik sendiri, selalu tersedia): `products.track_stock = false`. Kalau bibit suatu wangian habis, staf menandainya dari halaman admin (`scents.out_of_stock`): parfumnya tetap tampil sebagai stok habis dan tidak bisa dibeli. Seeder tidak menyentuh tanda ini. Produk umum (barang jadi) tetap memakai stok; pengaturan ini bisa diubah per produk dari admin.

| File | Isi | Status |
|---|---|---|
| `categories.csv` | kategori toko | ✅ 7 kategori |
| `sizes.csv` | ukuran botol + harga botol + default | ✅ 20 / 30 / 50 ml, botol Rp5.000 (berat kirim belum diisi) |
| `wangian.csv` | produk parfum (1 baris = 1 parfum = 1 produk) + tarif per ml | ✅ 92 parfum: 81 Regular (73 aktif) + 11 Exclusive, tarif dari daftar harga 2026-11-10 |
| `varian_parfum.csv` | pengecualian per varian parfum: harga khusus, harga coret, nonaktif | ✅ kosong (tidak wajib diisi) |
| `produk_umum.csv` | produk non-parfum (botol spray, souvenir, parfum mobil, …) | ✅ 16 produk, harga dari Shopee; ⚠️ 3 souvenir belum ada harga, **stok masih kosong** (produk umum memakai stok) |

8 parfum belum ada di daftar harga → disimpan sebagai **draft** (`aktif = tidak`), tidak tampil di website.

## Menjalankan

Database harus sudah dimigrasi ([`migrations/`](../migrations/README.md)): `go run ./cmd/migrate up`. Seeder menolak database yang belum dimigrasi.

Koneksi dari env yang sama dengan server (`.env` dibaca otomatis): `DATABASE_URL`, atau `DB_HOST`/`DB_PORT`/`DB_USER`/`DB_PASSWORD`/`DB_NAME`. Bisa juga `-dsn "postgres://..."`.

Cek dulu tanpa menyimpan apa pun:

```bash
go run ./seed -dry-run
```

Simpan:

```bash
go run ./seed
```

Buat akun **owner** (staf dengan semua akses). Perintah ini hanya membuat owner dan tidak membaca CSV. Login staf lewat `POST /api/v1/auth/login/admin`.

```bash
ADMIN_NAME="Owner" ADMIN_EMAIL="owner@example.com" ADMIN_PASSWORD="minimal-8-karakter" go run ./seed -admin
```

Aturan seeder:

- Semua dalam **satu transaksi**: ada 1 error → tidak ada yang tersimpan.
- Aman dijalankan berulang. Data dicocokkan lewat kode (`group_code`, `code`, `product_code`), ukuran lewat `volume_ml`.
- **Kolom kosong = tidak diubah.** Stok, teks, dan harga yang sudah diisi admin lewat website tidak terhapus kalau seeder dijalankan lagi dengan kolom kosong.
- **Harga tidak ditimpa.** Tarif per ml, harga botol, harga khusus varian parfum, dan harga produk umum hanya diisi kalau di database masih kosong. Setelah itu harga diubah dari admin, dan kolom CSV yang terisi dengan angka lain dilewati (jumlahnya dicetak sebagai `CATATAN`). Pilihan produk umum yang dimatikan dari admin tetap mati selama kolom `aktif`-nya kosong.
- **Teks yang diubah admin tidak ditimpa.** Seeder melewati nama, deskripsi, Inspired by, label aroma, untuk, dan cocok untuk produk yang bertanda `texts_edited_at`, juga nama wangiannya dan nama pilihan produk umumnya. Kolom lain produk itu (kategori, grade, ukuran, `aktif`, urutan) tetap mengikuti CSV, begitu juga stok produk umum yang diisi di CSV. `-timpa-teks` memaksa isi CSV.
- Setiap wangian otomatis dibuatkan semua kombinasi ukuran (default atau khusus produk) × Murni/Campur, langsung berharga sesuai rumus.
- Tidak ada yang dihapus. Wangian/produk parfum yang tidak ada lagi di `wangian.csv` dinonaktifkan, kecuali yang dibuat dari halaman admin (`seed_managed = false`): itu tidak disentuh.
- Wangian **tidak bisa dipindah** ke produk lain: `code` yang sudah tersimpan terikat ke produknya. Seeder menolak dengan pesan "sudah milik produk lain" dan tidak menyimpan apa pun.
- Stok produk umum yang diisi tercatat di riwayat stok (`stock_movements`).

### Perubahan 2026-11-20: 1 parfum = 1 produk (reset database sekali)

Sebelumnya 1 produk = 1 grup foto (mis. "Kasturi" berisi Kasturi Kijang & Kasturi Putih). Sekarang setiap parfum adalah produk sendiri ("Kasturi Kijang", "Kasturi Putih"). Kode wangian (`code`) tidak berubah, tetapi produknya berubah, jadi database yang pernah di-seed dengan format lama harus **di-reset sekali**. Langkah ini **menghapus semua data, termasuk akun**, jadi hanya untuk database yang belum berisi pesanan asli:

```bash
go run ./cmd/migrate status       # catat jumlah migrasi yang terpasang
go run ./cmd/migrate down -yes    # ulangi sampai semua migrasi pending (1x = 1 migrasi)
go run ./cmd/migrate up
go run ./seed
ADMIN_NAME="Owner" ADMIN_EMAIL="owner@example.com" ADMIN_PASSWORD="minimal-8-karakter" go run ./seed -admin
```

Database baru (belum pernah di-seed) tidak perlu reset.

### Percobaan 2026-12-07: nama lama dan "Inspired by" di website

Katalog kembali memakai nama lama (seperti sebelum 2026-11-27), dan teks "Inspired by" tampil ke pembeli. Nama lama masih percobaan di production; kalau ada kendala, katalog kembali ke nama tanpa merek. "Inspired by" tetap tampil seterusnya (keputusan 2026-12-10).

- `wangian.csv` dan `produk_umum.csv` berisi nama dan code lama. Kolom `untuk`, `cocok_untuk`, dan `deskripsi` tetap.
- Kolom `inspired_by` kembali ada di `wangian.csv`. Endpoint publik mengirimnya, dan pencarian publik ikut mencarinya.
- Tidak perlu reset database. `internal/ganti-nama.csv` (tidak di-commit) berisi peta dari code tanpa merek ke code lama, jadi `go run ./seed` mengganti nama di tempat: ID produk (nomor atelier), ID varian, isi tas, dan pesanan tetap.
- File tanpa merek disimpan di `seed/internal/tanpa-merek/` (tidak di-commit): peta ganti nama, peta merek hasil riset, dan peta foto.
- Cek dulu dengan `go run ./seed -dry-run`. Pada database yang masih bernama tanpa merek, hasilnya `ganti nama: 127`, `produk: 0 baru`, dan `dinonaktifkan: 0` (diuji 2026-12-07 di database sementara). Kalau ada produk baru atau yang dinonaktifkan, `internal/ganti-nama.csv` tidak terbaca di mesin itu: jangan lanjutkan, karena produk akan mendapat ID baru.

Kembali ke nama tanpa merek (langkah ini juga mengembalikan "Inspired by" ke catatan internal, jadi sejak 2026-12-10 sesuaikan dulu supaya kolom `inspired_by` dan teksnya tetap ada): batalkan commit percobaan ini (`git revert`), salin `internal/tanpa-merek/ganti-nama.csv` dan `internal/tanpa-merek/inspired_by.csv` kembali ke `internal/`, lalu `go run ./seed -dry-run` dan `go run ./seed`. Kalau dry run menyebut `CATATAN: teks n produk ... tidak ditimpa`, produk itu pernah diubah dari halaman admin dan akan tetap memakai nama lamanya: jalankan dengan `-timpa-teks` supaya semua nama dan Inspired by ikut kembali (perubahan teks dari admin untuk produk itu hilang).

## `wangian.csv`

1 baris = 1 parfum = 1 produk (1 halaman). Urutan baris = urutan produk di website (sekarang A–Z menurut nama).

Seeder sebenarnya masih bisa menggabungkan beberapa baris dengan `group_code` yang sama menjadi 1 produk berisi beberapa wangian. Katalog tidak memakai cara itu lagi, dan test `TestSeedFilesAreConsistent` menjaga agar setiap `group_code` unik.

| Kolom | Isi |
|---|---|
| `grade` | `regular` / `exclusive`. Nama sama di grade berbeda = **2 parfum berbeda** (mis. tarif Regular 4.000/ml dan Exclusive 5.000/ml), dengan alamat berbeda: `<nama>` dan `<nama>-exclusive` |
| `group_code` | kode produk, sekaligus alamat halaman, unik: huruf kecil, angka, dan `-` (mis. `kasturi-kijang` → `/produk/kasturi-kijang`). **Jangan diubah** setelah dipakai |
| `group`, `category` | nama produk (mis. "Kasturi Kijang"), kategori. Nama dilewati untuk produk yang teksnya sudah diubah dari halaman admin (lihat aturan seeder) |
| `inspired_by` | teks setelah "Inspired by" di website, maksimal 255 karakter. Tampil di kartu dan halaman produk, dan ikut pencarian. Selama kolom ini ada di file, isinya selalu diterapkan: sel kosong **mengosongkan** `inspired_by` di database. Dilewati untuk produk yang teksnya sudah diubah dari halaman admin |
| `note1`, `note2` | 2 label aroma: amber, aromatic, balsamic, citrus, creamy, floral, fresh, fruity, musk, oud, powdery, sweet, woody |
| `tarif_murni` | tarif **bibit** Rp/ml. Hanya mengisi wangian baru atau yang tarifnya masih kosong; tarif yang sudah ada diubah dari halaman admin. Wangian tanpa tarif tidak dijual |
| `tarif_campur` | tarif **parfum** Rp/ml, dengan aturan yang sama |
| `ukuran` | kosong = ukuran default (20/30/50). Isi mis. `10;15;30` kalau produk ini hanya dijual di ukuran itu (harus ada di `sizes.csv`) |
| `aktif` | kosong = aktif; `tidak` = produk draft (tidak tampil) |
| `code` | kode wangian, unik (juga kunci `varian_parfum.csv`). Jangan diubah langsung; lihat `internal/ganti-nama.csv` |
| `varian`, `image` | nama wangian (untuk produk 1 wangian sama dengan `group`), nama file foto produk |
| `untuk` | `pria` / `wanita` / `unisex` (huruf besar/kecil bebas). Kosong = tidak diubah |
| `cocok_untuk` | momen, dipisah `;`: `harian`, `kantor`, `malam`, `acara`, `santai`, `olahraga`, `ibadah`. Berisi `ibadah` = cocok untuk ibadah. Kosong = tidak diubah |
| `deskripsi` | teks halaman produk. Kosong = tidak diubah. Dilewati untuk produk yang teksnya sudah diubah dari halaman admin |

## `internal/inspired_by.csv` — opsional, tidak di-commit

Cara kedua mengisi `inspired_by`, tanpa menulisnya di file yang di-commit. Sejak 2026-12-07 teks "Inspired by" ditulis di kolom `inspired_by` milik `wangian.csv`, jadi file ini tidak dipakai. Kalau file ini ada, isinya mengalahkan kolom di `wangian.csv`.

| Kolom | Isi |
|---|---|
| `code` | `group_code` produk di `wangian.csv` |
| `inspired_by` | teks setelah "Inspired by", maksimal 255 karakter. Tampil di website dan ikut pencarian, sama seperti kolom di `wangian.csv` |

- Folder `seed/internal/` ada di `.gitignore`. Simpan salinannya di luar repo.
- File tidak ada dan `wangian.csv` tanpa kolom `inspired_by`: `inspired_by` di database tidak diubah.
- `code` yang tidak ada di `wangian.csv` membuat seed gagal, jadi setelah ganti nama `code` di file ini harus ikut diganti.

## `internal/ganti-nama.csv` — ganti nama di tempat, tidak di-commit

Mengganti `group_code`/`code` tanpa membuat produk baru: ID produk (nomor atelier), ID varian, isi tas, dan foto tetap; alamat halaman dan kode varian ikut berganti. Snapshot nama di pesanan lama tidak diubah.

| Kolom | Isi |
|---|---|
| `jenis` | `produk` (products.code + slug, juga kode varian produk umum), `wangian` (scents.code + kode varian parfum), atau `varian` (kode satu varian produk umum, `<product_code>-<slug label>`, saat labelnya diganti) |
| `code_lama`, `code_baru` | code sebelum dan sesudah |

- Dijalankan di awal seed, dalam transaksi yang sama, berurutan dari atas.
- `code_lama` yang tidak ada lagi di database dilewati, jadi file ini boleh menumpuk dan aman dijalankan berulang (juga di database baru).
- `code_baru` harus ada di CSV katalog (atau jadi `code_lama` di baris berikutnya). Kalau `code_baru` sudah dipakai produk/wangian/varian lain, seed gagal dan semuanya di-rollback.
- Label varian produk umum yang diganti di `produk_umum.csv` tanpa baris `varian` di sini menjadi varian baru, dan varian berlabel lama tetap aktif.

## Konverter XLSX pemilik (`scripts/tanpa-merek/konversi.py`)

Membaca XLSX nama baru yang sudah diisi pemilik (sheet `Parfum` dan `Produk umum`), lalu menulis `wangian.csv`, `produk_umum.csv`, `varian_parfum.csv`, dan file `internal/` (`ganti-nama.csv`, `inspired_by.csv`, `ganti-foto.csv` untuk rename foto frontend). Hanya Python 3 bawaan, tanpa paket tambahan.

```bash
python3 scripts/tanpa-merek/konversi.py /path/ke/file-pemilik.xlsx --periksa   # laporan saja
python3 scripts/tanpa-merek/konversi.py /path/ke/file-pemilik.xlsx             # tulis CSV
go test ./src/config/seeders/ && go run ./seed -dry-run
```

- Nama diganti hanya kalau `Setuju?` = Ya/Ganti dan `Nama dipilih` lengkap; sisanya memakai nama lama dan dilaporkan.
- `Untuk`, `Cocok untuk`, `Ibadah`, dan `Deskripsi final` diterapkan ke semua parfum yang cocok.
- Ditolak (tidak ada file yang ditulis): nama ganda, code bentrok, nilai Untuk/Cocok untuk yang tidak dikenal, dan nama baru yang masih memuat kata dari nama lama/merek di baris yang sama.
- File XLSX tetap di luar repo.

## `sizes.csv`

| Kolom | Isi |
|---|---|
| `label`, `volume_ml` | "30 ml", 30 (unik) |
| `bottle_price` | harga botol, ditambahkan ke harga Murni & Campur. Dipakai saat ukurannya pertama kali dibuat; setelah itu harga botol diubah dari admin |
| `weight_gram` | berat kirim untuk ongkir |
| `default` | `ya` = dijual untuk semua parfum. Ukuran tanpa `ya` (mis. 10 ml) hanya dipakai produk yang mencantumkannya di kolom `ukuran` |

## `varian_parfum.csv` — pengecualian (opsional)

Biasanya kosong. Isi 1 baris hanya untuk varian yang berbeda dari aturan umum. Kunci: `scent_code` + `ml` + `tipe`. Kolom `product` dan `varian` hanya supaya mudah dibaca.

| Kolom | Isi |
|---|---|
| `scent_code` | kode wangian dari `wangian.csv` |
| `ml` | ukuran yang dijual untuk produk itu |
| `tipe` | `murni`/`bibit` atau `campur`/`parfum` |
| `harga_khusus` | mengalahkan rumus. Hanya mengisi varian yang belum punya harga khusus; yang sudah ada diubah atau dihapus dari admin. Kosong = tidak diubah |
| `harga_coret` | opsional |
| `aktif` | `tidak` = sembunyikan kombinasi ini. Kosong = tidak diubah. Bibit habis ditandai dari halaman admin, bukan di sini |
| `stok` | opsional; hanya dipakai kalau produknya diatur `track_stock` |

```csv
product,varian,scent_code,ml,tipe,harga_khusus,harga_coret,aktif
Lavender,Lavender,lavender,30,murni,85000,95000,
Kasturi Kijang,Kasturi Kijang,kasturi-kasturi-kijang,50,campur,,,tidak
```

## `produk_umum.csv`

1 baris = 1 pilihan. Baris dengan `product_code` sama = 1 produk. Produk tanpa pilihan = 1 baris dengan `label` kosong. Harga produk umum diisi langsung (`harga`).

| Kolom | Isi |
|---|---|
| `product_code` | kode produk, huruf kecil + `-` |
| `product_name`, `category` | nama & kategori. Nama dilewati untuk produk yang namanya sudah diubah dari halaman admin |
| `label` | nama pilihan ("Label dengan foto", "Lemon"); kosong kalau tidak ada pilihan. Nama yang diberi dari halaman admin tidak ditimpa |
| `harga` | hanya mengisi pilihan yang belum punya harga (pilihan itu langsung aktif); harga yang sudah ada diubah dari halaman admin |
| `stok`, `aktif` | kosong = tidak diubah |
| `weight_gram` | berat kirim |

Catatan data dari Shopee (2026-11-08): harga 3 souvenir per pilihan belum diketahui (kosong), dan listing "PARFUM MOBIL" punya 15 pilihan di Shopee tapi baru 12 yang tercatat.
