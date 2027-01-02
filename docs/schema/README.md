# Schema — Station Parfume

| File | Isi |
|---|---|
| [`../../migrations/`](../../migrations/README.md) | Migrasi goose: `00001_init.sql` = DDL lengkap PostgreSQL (15 tabel, FK, CHECK, index, soft delete). Dijalankan dengan `go run ./cmd/migrate up` |
| [`../../src/repository/`](../../src/repository/) | Struct GORM: `user.go`, `catalog.go`, `stock.go` (riwayat stok), `order.go` |
| [`../../src/catalog/`](../../src/catalog/) | Aturan bersama: varian tampil dan bisa dibeli atau tidak, harga, stok tersedia, `SetStock`, "buat kombinasi" |
| [`../../src/config/seeders/`](../../src/config/seeders/) + [`../../seed/`](../../seed/) | Seeder dari CSV (`go run ./seed`), lihat [`seed/README.md`](../../seed/README.md) |

**Update lupa kata sandi (2026-12-10):** tanpa migrasi.

- `GET /auth/forgot-password` menjawab `enabled`: email terpasang (`SMTP_*`) dan `FRONTEND_URL` terisi. Email mati: `POST /auth/forgot-password` menjawab 503, sedangkan tautan yang sudah terkirim tetap bisa dipakai sampai habis waktunya.
- `POST /auth/forgot-password` (5 per 15 menit per IP) menjawab 200 untuk setiap email yang valid, lalu mencari akun dan mengirim email di latar, jadi jawaban dan waktunya tidak membocorkan akun mana yang terdaftar.
- Hanya pembeli yang punya kata sandi (`role = user`, `provider = local`) yang dikirimi tautan `FRONTEND_URL/atur-password#token=<token>`. Token 32 byte acak; yang disimpan hanya SHA-256-nya, di Redis: `password-reset:<hash>` berisi id user (30 menit), `password-reset-user:<id>` berisi hash terbaru (tautan baru mematikan yang lama), dan `password-reset-wait:<id>` menahan email berikutnya selama 2 menit.
- `POST /auth/reset-password` (10 per menit per IP) memeriksa kata sandi dulu (400), lalu memakai token sekali (`GETDEL`; habis, kedaluwarsa, atau tergantikan: 410), mengganti `password_hash`, dan mengakhiri semua sesi akun itu (`revoked-before:<id>`, sama seperti kata sandi baru dari staf). Tidak ada login otomatis: pembeli masuk lagi dengan kata sandi barunya.

**Update hapus produk dari admin (2026-12-10):** kolom `products.removed_at` (migrasi `00009`).

- `DELETE /admin/products/:id` (owner, admin) mengarsipkan produk (`status = archived`) dan mengisi `removed_at`, dalam satu `UPDATE`. Berlaku untuk semua produk, termasuk yang dari CSV. Produk yang sudah dihapus menjawab 200 tanpa perubahan.
- Baris produk, wangian, varian, foto, dan stoknya tidak disentuh, jadi pesanan, pembayaran, riwayat stok, dan isi tas yang menyebutnya tetap utuh. Varian produk yang diarsipkan tidak bisa dibeli (`catalog.Listed`), dan tas menampilkannya sebagai tidak tersedia.
- Kode dan slug tetap terpakai: produk baru dengan nama yang sama dijawab 409, dan baris CSV dengan kode itu tidak membuat produk baru.
- Seeder melewati produk yang bertanda `removed_at`, beserta wangian, ukuran, dan varian CSV-nya, dan menyebut kodenya di laporan (`CatalogReport.Removed`).
- Menghidupkan lagi: `PATCH /admin/products/:id` dengan `status` `active` atau `draft` mengosongkan `removed_at`. Halaman admin tidak punya tombolnya.

**Update pilihan barang dari admin (2026-12-10):** tanpa migrasi.

- `POST /admin/products/:id/variants` menambah satu pilihan ke produk umum, dengan harga dan stok awal (`stock_movements` `initial`), di urutan paling akhir (`sort_order` terbesar + 1).
- `label` wajib dan unik per produk tanpa membedakan besar kecil huruf (409). Nama yang kodenya (`<product_code>-<slug label>`) sudah dipakai juga 409, karena `variants.code` unik.
- Kalau produk itu baru punya satu pilihan tanpa nama, `existing_label` wajib dan menamai pilihan itu (kodenya tetap) dalam transaksi yang sama, lalu produk bertanda `texts_edited_at`. Untuk produk lain `existing_label` ditolak (400).
- Seeder mencocokkan baris `produk_umum.csv` berlabel kosong dengan pilihan tanpa nama atau dengan kode produknya, tidak menimpa nama pilihan produk yang bertanda `texts_edited_at`, dan menomori urutan pilihan dari CSV per produk, jadi pilihan tambahan dari admin tetap paling akhir.

**Update produk baru dari admin (2026-12-09):** kolom `products.seed_managed` (migrasi `00008`).

- `POST /admin/products` bisa membuat produk yang langsung dijual dalam satu permintaan: parfum dengan `scent` (wangian pertama bernama dan berkode sama dengan produknya, lalu semua kombinasi ukuran × murni/campur), produk umum dengan `variant` (pilihan pertama, harga, dan stok awal yang tercatat di `stock_movements` sebagai `initial`). Semuanya satu transaksi.
- `code` dan `slug` dibuat dari nama, paling panjang 60 karakter. Kode yang sudah dipakai: 409. Parfum Exclusive yang namanya sama dengan parfum yang sudah ada mendapat akhiran `-exclusive`, seperti di CSV.
- Produk yang dibuat lewat API bertanda `seed_managed = false` dan `texts_edited_at` terisi. Seeder tidak mengarsipkannya, tidak menonaktifkan wangiannya, dan tidak menimpa teksnya. Tampil atau tidaknya diatur dengan `PATCH /admin/products/:id` (`status` `active` atau `draft`).
- Produk dari CSV bertanda `seed_managed = true`: `status`-nya ditulis ulang seeder di setiap seed, jadi mengubahnya lewat API hanya bertahan sampai seed berikutnya.
- Begitu kode produk buatan admin ditulis di CSV, seeder mengambil alih produk itu (`seed_managed = true`) dan menyebutnya di laporan. Teks dan harganya tetap yang dari admin.
- Urutan: `sort_order` parfum baru = banyaknya parfum CSV (tidak termasuk yang diarsipkan) yang namanya sama atau lebih awal menurut abjad, dikurangi 1 (`catalog.PerfumeSortOrder`). Itu sama dengan `sort_order` parfum CSV tepat sebelumnya, jadi parfum baru tampil setelah parfum itu. Seeder menghitungnya lagi di setiap seed. Daftar produk diurutkan `sort_order`, lalu nama, lalu `id`. Produk umum baru di urutan terakhir.

**Update akun (2026-12-09):** tanpa migrasi.

- `GET /users` menerima `role`, `q`, `limit`, dan `offset`. Admin hanya melihat pembeli; owner melihat semua akun. Setiap akun membawa `created_at`, `order_count`, dan `open_order_count`.
- `PUT /users/:id/password` memasang kata sandi baru untuk satu akun (bukan akun Google, bukan akun owner).
- `DELETE /users/:id` menutup akun. Baris **pembeli** dikosongkan dalam satu `UPDATE` bersama `deleted_at`: nama menjadi "Akun dihapus", email string kosong, nomor HP, foto, dan `provider_sub` NULL, `password_hash` diganti `-`. Tasnya dihapus, pesanan dan pembayarannya tetap. Ini tidak bisa dikembalikan. Akun **staf** hanya di-soft-delete, supaya namanya tetap ada untuk riwayat.
- Kata sandi baru dan penghapusan mengakhiri semua sesi akun itu. Kunci Redis `revoked-before:<id user>` berisi detik Unix; `AuthMiddleware` dan `RefreshTokenMiddleware` menolak (401) token yang `iat`-nya lebih kecil. Kuncinya hidup selama umur refresh token. Akibatnya, masuk lagi pada detik yang sama dengan penggantian kata sandi masih ditolak; satu detik kemudian sudah bisa.
- Kalau tabel `users` dikosongkan dengan `RESTART IDENTITY` (database uji), kosongkan juga Redis, supaya kunci lama tidak menolak akun baru yang ber-id sama.

**Update teks dari admin (2026-12-09):** kolom `products.texts_edited_at` (migrasi `00007`). `PATCH /admin/products/:id` mengisinya begitu nama, deskripsi, Inspired by, label aroma, untuk, atau cocok untuk benar-benar berubah. Seeder melewati teks produk yang bertanda ini (dan nama wangiannya) dan menyebutnya di laporan; `go run ./seed -timpa-teks` memaksa isi CSV dan menghapus tandanya. Mengganti nama parfum tidak mengubah `slug`; wangian yang namanya sama dengan nama lama produk ikut berganti nama. Harga produk umum sekarang mengikuti aturan harga parfum: CSV hanya mengisi yang masih kosong.

**Update bibit habis (2026-12-08):** kolom `scents.out_of_stock` (migrasi `00006`). Staf menandai bibit satu wangian habis lewat `PATCH /admin/scents/:id`. Parfumnya **tetap tampil** di katalog dan di halamannya dengan `in_stock: false`, tetapi tidak bisa masuk keranjang dan tidak bisa di-checkout (`catalog.Listed` = tampil, `catalog.Purchasable` = bisa dibeli). `scents.is_active = false` tetap berarti disembunyikan, dan seeder tetap memakainya untuk wangian yang tidak ada lagi di CSV. Karena itu tanda bibit habis punya kolom sendiri yang tidak disentuh seeder. Diuji di tes integrasi: tampil sebagai stok habis, keranjang dan checkout menolak, seed ulang tidak menghapus tandanya.

**Update pesanan (2026-11-30) — tahap 4, cara kirim dan aksi staf:** pembeli memilih cara kirim saat checkout: **Wahana** (gratis, khusus Jabodetabek, Jawa Tengah, Jawa Timur), **J&T / JNE** (ongkir COD, dibayar tunai ke kurir saat paket tiba, wajib disetujui), **diantar toko** (gratis, khusus Kab. Karawang), atau **ambil di toko**. Website hanya menagih harga barang lewat DOKU, jadi `shipping_fee` tetap 0. Migrasi `00005` menambah cara kirim, kurir, cara bayar ongkir, resi, waktu dikemas/kembali/dana kembali, jumlah dana kembali, status `RETURNED`, dan tabel `order_events` (riwayat pesanan untuk staf). `PUT /orders/:id/status` diganti aksi staf di `/admin/orders/:id/*` (§5), ditambah `POST /orders/:id/pay/check` (§5b). Diuji di tes integrasi: alur kirim dan ambil di toko lengkap, kirim ulang paket COD yang ditolak, dana kembali sebagian dengan stok kembali yang tepat, cek peran, klik ganda bersamaan, dan cek bayar tanpa webhook.

**Update (2026-11-11) — schema disederhanakan ke kebutuhan sekarang (26 → 15 tabel):** reseller, voucher & promo, alamat tersimpan, audit log, stok multi lokasi, tabel `shipments`, serta kurir & nomor resi (tracking, menyusul di MVP berikutnya) dihapus. Stok produk umum sekarang langsung di `variants.stock` / `variants.reserved`; riwayatnya tetap di `stock_movements`. Pesanan dikirim manual dari toko: admin cukup mengubah status ke `SHIPPED`. Schema menjadi migrasi goose pertama `migrations/00001_init.sql`; server menolak start kalau database belum di versi migrasi terbaru. Fitur yang dihapus bisa ditambahkan lagi nanti sebagai migrasi baru (lihat §6).

**Update pembayaran (2026-11-16) — DOKU Checkout:** aktivasi Midtrans ditolak final (13 Nov), jadi gateway diganti **DOKU Checkout** (akun Personal untuk usaha perorangan). Alur, aturan keamanan, dan tabel tetap sama (§5b). Migrasi `00003` mengubah `payments.reference_id` menjadi teks (invoice DOKU = nomor pesanan + `P` + nomor percobaan) dan mengizinkan `provider = 'doku'`. Diuji dengan server DOKU palsu (signature HMAC asli), termasuk channel yang tidak bisa dibatalkan (e-wallet) dan notifikasi SUCCESS yang datang sebelum status DOKU berubah.

**Update pembayaran (2026-11-12) — Midtrans Snap (sudah diganti, lihat di atas):** akun Xendit ditolak (usaha perorangan, belum PT), jadi gateway diganti **Midtrans Snap**, yang menerima merchant perorangan. Alur, aturan keamanan, dan tabel tetap sama (§5b). Migrasi `00002` mengizinkan `payments.provider = 'midtrans'`. Diuji dengan server Midtrans palsu (signature asli), termasuk order yang kedaluwarsa sebelum pembeli memilih metode bayar.

**Update pembayaran (2026-11-10) — M8 Xendit (sudah diganti, lihat di atas):** Midtrans dihapus; pembayaran lewat **Xendit Payment Sessions** (hosted checkout). Alur & kontrak API di §5b. Tabel tidak berubah (`payments`, `payment_events` sudah ada); transisi baru di Go: order `EXPIRED/CANCELLED → PAID` khusus untuk pembayaran yang terverifikasi datang terlambat. Diuji: 26 skenario dengan server Xendit palsu + regresi 40 cek.

**Update stok & foto (2026-11-10):** `products.track_stock` — parfum diracik sendiri → `false` (selalu tersedia, tidak di-reserve, tidak ada riwayat stok; bibit habis = nonaktifkan wangian/varian, sejak 2026-12-08 ditandai `scents.out_of_stock`, lihat di atas). Produk umum (barang jadi) → `true`. Bisa diubah admin per produk; `order_items.track_stock` menyimpan snapshot-nya. Foto: `product_images.url` = link CDN (file di-upload ke storage/CDN, bukan ke backend); endpoint admin tambah/ubah/hapus foto. Diuji: 40 cek HTTP lolos.

**Update harga (2026-11-10):** harga parfum dihitung, bukan diketik per varian: `tarif per ml wangian (murni = bibit / campur = parfum) × ml + harga botol ukuran`. Tarif ada di `scents`, harga botol di `sizes` (Rp5.000 semua ukuran), ukuran default 20/30/50 ml dan ukuran khusus per produk di `product_sizes`. `variants.price` sekarang = harga khusus opsional (mengalahkan rumus). Exclusive diganti 4 foto baru (11 wangian). Diuji: 28 cek HTTP lolos (harga rumus, ubah tarif, harga khusus, ukuran 10 ml khusus, reseller, snapshot order).

**Status (2026-11-09):** katalog lepas dari Shopee. Pembayaran lewat Xendit (tabel `payments`/`payment_events`; kode pembayaran masih Midtrans sampai M8). Diuji di Postgres 17 sementara: schema ter-apply bersih, seed idempoten (menjalankan ulang tidak menghapus harga/stok yang diisi admin), dan 43 cek HTTP lolos: katalog publik, admin (produk → wangian → kombinasi otomatis → harga massal → stok), hak akses per peran, harga reseller, checkout dengan reservasi stok, bayar, batal, dan kedaluwarsa.

---

## 1. Prinsip desain

1. **Katalog milik sendiri.** Tidak ada kolom `shopee_*`. Struktur parfum diambil dari foto produk (bukan dari listing Shopee yang tidak konsisten).
2. **1 halaman = 1 parfum** (sejak 2026-11-20; sebelumnya 1 grup foto). Produk "Kasturi Kijang" berisi 1 wangian, jadi pembeli cukup memilih **Ukuran → Tipe (Murni/Campur)**. Skema tetap mendukung 1 produk berisi beberapa wangian (dulu "Kasturi" berisi Kasturi Kijang & Kasturi Putih); pilihan **Varian** hanya perlu kalau wangiannya lebih dari 1.
3. **Harga dihitung dari tarif per ml, stok per kombinasi** (wangian × ukuran × tipe). Setiap kombinasi bisa dimatikan.
   ```
   harga = tarif per ml wangian (murni/"bibit" atau campur/"parfum") × volume + harga botol ukuran
   Lavender 30 ml murni  = 3.000 × 30 + 5.000 = Rp95.000
   Lavender 30 ml campur = 1.500 × 30 + 5.000 = Rp50.000
   ```
   `variants.price` = harga khusus opsional yang mengalahkan rumus (promo, ukuran spesial).
4. **Mudah untuk admin.** Tambah wangian + tarifnya → semua kombinasi ukuran × tipe dibuat otomatis dan langsung berharga. Tarif satu grup diubah sekaligus. Kode varian (SKU) dibuat otomatis, admin tidak pernah mengetiknya.
5. **Uang = `BIGINT` rupiah**, `int64` di Go. Total order divalidasi CHECK di database.
6. **Stok tidak pernah diubah diam-diam.** Setiap perubahan `variants.stock` tercatat di `stock_movements` (siapa, kenapa, order mana).
7. **Sesuai kebutuhan sekarang dulu.** 1 toko, harga sama untuk semua pembeli, ongkir tidak lewat website (COD ke kurir, gratis, atau ambil di toko), alamat diketik saat checkout. Fitur berikutnya ditambahkan sebagai migrasi baru saat benar-benar dibutuhkan (§6).

## 2. Tabel

```
1. users (role: user|owner|admin|warehouse|cs)
2. categories (parent_id) · products (kind perfume|general, track_stock) · scents (+ tarif per ml) · product_images
   · sizes (+ harga botol, is_default) · product_sizes (ukuran khusus)
   · variants (price = harga khusus; stock, reserved untuk produk umum)
3. carts · cart_items
4. orders (alamat snapshot, cara kirim, kurir & resi, expires_at) · order_items (snapshot) · order_events (riwayat, staf)
5. stock_movements (riwayat stok)
6. payments · payment_events (DOKU)
```

### ERD

```mermaid
erDiagram
    categories ||--o{ categories : "sub-kategori"
    categories ||--o{ products : groups
    products ||--o{ scents : "wangian (parfum)"
    products ||--o{ product_images : has
    products ||--o{ variants : "dijual sebagai"
    scents |o--o{ variants : "wangian"
    sizes |o--o{ variants : "ukuran"
    products ||--o{ product_sizes : "ukuran khusus"
    sizes ||--o{ product_sizes : ""
    variants ||--o{ stock_movements : "riwayat stok"
    users ||--o| carts : owns
    carts ||--o{ cart_items : contains
    variants ||--o{ cart_items : ""
    users ||--o{ orders : places
    orders ||--|{ order_items : "snapshot"
    variants |o--o{ order_items : "referensi"
    orders |o--o{ stock_movements : "penjualan"
    orders ||--o{ payments : "DOKU"
    payments |o--o{ payment_events : webhooks
    orders ||--o{ order_events : "riwayat"
    users |o--o{ order_events : "pelaku"

    products {
        bigint id PK
        varchar kind "perfume|general"
        bool track_stock "parfum: false"
        varchar code "unik, stabil"
        varchar name "Lavender"
        varchar grade "regular|exclusive"
        varchar inspired_by "tampil di website"
        varchar audience "pria|wanita|unisex"
        jsonb occasions "harian, kantor, ..., ibadah"
        varchar note_primary "13 label (CHECK)"
        varchar note_secondary
        varchar status "draft|active|archived"
        bool seed_managed "false = dibuat dari admin"
        timestamptz texts_edited_at "teks diubah dari admin"
        timestamptz removed_at "dihapus dari admin"
    }
    scents {
        bigint id PK
        bigint product_id FK
        varchar code "lavender"
        varchar name "Lavender"
        bigint price_per_ml_murni "tarif bibit"
        bigint price_per_ml_campur "tarif parfum"
        bool is_active "false = disembunyikan"
        bool out_of_stock "bibit habis"
    }
    sizes {
        bigint id PK
        varchar label "30 ml"
        int volume_ml "unik"
        bigint bottle_price "Rp5.000"
        bool is_default "20/30/50"
        int weight_gram
    }
    variants {
        bigint id PK
        bigint product_id FK
        bigint scent_id FK "parfum"
        bigint size_id FK "parfum"
        varchar concentration "murni|campur"
        varchar label "produk umum"
        varchar code "otomatis"
        bigint price "harga khusus (opsional)"
        bigint compare_at_price
        int stock "produk umum"
        int reserved "tertahan order belum bayar"
        bool is_active
    }
    orders {
        varchar order_no
        varchar status "+ RETURNED"
        bigint subtotal
        bigint shipping_fee "0 (ongkir tidak lewat DOKU)"
        bigint total
        varchar delivery_method "courier|pickup"
        varchar courier "wahana|jnt|jne|kurir_toko"
        varchar shipping_payment "cod|free|paid"
        varchar tracking_number "resi"
        timestamptz shipped_at "status SHIPPED"
        bigint refund_amount "bisa sebagian"
    }
    order_events {
        bigint order_id FK
        varchar action "paid, shipped, returned, ..."
        varchar status_from
        varchar status_to
        bigint actor_user_id FK "NULL = sistem/DOKU"
        text note
        jsonb data "mis. resi lama"
    }
    order_items {
        bigint variant_id FK "nullable"
        varchar product_name "snapshot"
        varchar scent_name "snapshot"
        varchar size_label "snapshot"
        varchar concentration "snapshot"
        bigint unit_price "harga saat checkout"
        bigint price_per_ml "snapshot tarif"
        bigint bottle_price "snapshot botol"
    }
```

## 3. Keputusan penting

1. **`products.kind`.** Parfum wajib punya grade + 2 label aroma (CHECK); produk umum tidak boleh punya. Varian parfum wajib `scent + size + concentration`; varian umum ketiganya NULL dan boleh punya `label` (CHECK `variants_shape_chk`). FK komposit `(scent_id, product_id)` menjamin wangian milik produk yang sama.
2. **Regular dan Exclusive bernama sama = 2 parfum berbeda** (mis. produk Regular dan Exclusive dengan nama yang sama). Karena itu kunci wangian adalah `code`, bukan nama.
3. **Harga parfum dihitung** (`catalog.ListPrice`): `variants.price` kalau diisi (harga khusus), kalau tidak `tarif wangian × volume + harga botol`. Tarif disimpan **per wangian** karena 1 foto bisa berisi tarif berbeda (mis. 4.000/2.000 dan 5.000/3.000 di poster yang sama); admin bisa mengubah tarif 1 produk sekaligus. Wangian tanpa tarif tidak dijual. Produk umum memakai `variants.price` (wajib kalau aktif, CHECK).
4. **Ukuran = tabel.** `is_default` = dijual untuk semua parfum (20/30/50 ml). Parfum tertentu bisa punya daftar sendiri di `product_sizes` (mis. hanya 10/15/30 ml); daftar ini menggantikan ukuran default untuk produk itu. 1 ukuran = 1 jenis botol, jadi harga botol ada di `sizes`. **Tipe = Murni ("bibit") / Campur ("parfum")** tetap (CHECK).
5. **Stok hanya untuk produk `track_stock = true`** (produk umum), langsung di `variants.stock` (1 toko). Parfum diracik sendiri → selalu tersedia (`available: null` di API), kecuali bibit wangiannya ditandai habis (`scents.out_of_stock`): variannya tetap tampil dengan `in_stock: false` dan tidak bisa dibeli. Untuk produk yang dihitung: **reserve → potong.** Checkout menambah `reserved` (stok tersedia = `stock − reserved`). Saat order `PAID`, `stock` dan `reserved` dikurangi dan dicatat `sale` di `stock_movements`. `CANCELLED`/`EXPIRED` sebelum bayar hanya melepas `reserved`. Order tidak dibayar dalam 24 jam otomatis `EXPIRED` (`ExpireOverdueOrders`, dijalankan tiap 5 menit dari `main.go`). Baris varian dikunci urut `variant_id` → checkout bersamaan tidak deadlock.
6. **Paket diantar sendiri oleh toko, pembeli memilih caranya.** `delivery_method` = `courier` atau `pickup`. Untuk `courier`: `courier` = `wahana`/`jnt`/`jne`/`kurir_toko` dan `shipping_payment` = `cod`/`free`/`paid` (`paid` = ongkir kirim ulang sudah dibayar lewat WhatsApp). Daftar kurir dan wilayahnya ada di `order/services/shipping.go` (bukan CHECK), jadi menambah kurir cukup ubah kode; frontend mengambilnya dari `GET /shipping/options` dan server mengecek ulang saat checkout. J&T/JNE wajib `cod_terms_accepted` (tersimpan di `cod_agreed_at`). Ongkir tidak lewat DOKU, jadi `shipping_fee = 0`. Resi (`tracking_number`) dicatat staf saat kirim; tidak unik karena satu paket bisa berisi dua pesanan. Ambil di toko tidak menyimpan alamat, kurir, resi, atau cara bayar ongkir (CHECK `orders_pickup_chk`). Nomor HP penerima disimpan dalam format `08…`.
7. **Snapshot di `order_items`.** Nama produk, wangian, ukuran, tipe, kode, harga, tarif per ml, dan harga botol disalin saat checkout, jadi perubahan tarif tidak mengubah order lama. FK ke varian/produk hanya referensi (`ON DELETE SET NULL`).
8. **Peran tetap.** `owner` (semua + kelola akun staf), `admin` (produk, harga, stok, pesanan termasuk batal & dana kembali, akun pembeli), `warehouse` (stok, kemas, kirim, resi, paket kembali, selesai, ganti ke ambil di toko), `cs` (lihat pesanan). Login staf lewat `/auth/login/admin` (atau `/auth/login` biasa).
9. **Soft delete + partial unique index** di tabel utama (akun pembeli yang dihapus juga dikosongkan datanya, lihat update akun di atas); tabel log (`stock_movements`, `payment_events`) append-only.
10. **Riwayat pesanan (`order_events`).** Setiap perubahan status dan aksi staf (ubah resi, ganti ke ambil di toko, pembayaran ganda) dicatat dengan pelaku (`actor_user_id`, NULL = sistem/DOKU), catatan, dan data (mis. resi lama saat kirim ulang). Hanya tampil untuk staf.
11. **Notifikasi (`src/notify`).** `Notifier` (dibayar, dikirim, siap diambil, paket kembali) dipanggil setelah transaksi commit, sekali per perubahan. Sekarang hanya mencatat ke log; nanti `WhatsAppCloudNotifier` lewat WhatsApp Cloud API (Coexistence dengan nomor WA Business toko) tanpa mengubah logika pesanan.
12. **Skala.** ±60 produk × 2 wangian × 3 ukuran × 2 tipe ≈ 750 varian, puluhan ribu order/tahun — kecil untuk PostgreSQL. Index sudah ada untuk listing publik, filter grade/label, riwayat stok, order per user/status, dan order yang akan kedaluwarsa.

### Catatan GORM

- **Jangan `AutoMigrate`.** Partial index, CHECK, dan FK komposit hanya ada di migrasi SQL (`migrations/`).
- Field `bool` (`IsActive`) sengaja **tanpa** tag `default`, supaya `false` bisa disimpan.
- Kolom nullable memakai pointer (`*int64` untuk `price`, `*string`, `*time.Time`).

## 4. Status order

| `orders.status` | Dikirim (`courier`) | Ambil di toko (`pickup`) | Stok |
|---|---|---|---|
| `PENDING_PAYMENT` | Belum bayar (batas `expires_at`) | sama | di-reserve |
| `PAID` | Pembayaran DOKU terverifikasi | sama | dipotong (`sale`) |
| `PROCESSING` | Dikemas | **Siap diambil** | — |
| `SHIPPED` | Dikirim (kurir + resi) | — | — |
| `RETURNED` | Paket kembali ke toko (mis. COD ditolak) | — | — |
| `COMPLETED` | Selesai | Sudah diambil | — |
| `CANCELLED` | Dibatalkan | sama | reservasi dilepas (kalau belum bayar) |
| `EXPIRED` | Tidak dibayar sampai batas waktu | sama | reservasi dilepas |
| `REFUNDED` | Dana dikembalikan (`refund_amount`, bisa sebagian) | sama | kembali kalau `restock` (lihat bawah) |

Alur per cara kirim (`repository.CanOrderTransition(method, from, to)`):

- **Semua:** `PENDING_PAYMENT → PAID | CANCELLED | EXPIRED`. `PAID` dan `EXPIRED` hanya dari sistem pembayaran.
- **courier:** `PAID → PROCESSING | SHIPPED | REFUNDED`, `PROCESSING → SHIPPED | REFUNDED`, `SHIPPED → COMPLETED | RETURNED | REFUNDED`, `RETURNED → SHIPPED` (kirim ulang) `| REFUNDED`, `COMPLETED → REFUNDED`.
- **pickup:** `PAID → PROCESSING | REFUNDED`, `PROCESSING → COMPLETED | REFUNDED`, `COMPLETED → REFUNDED`.

Paket COD yang ditolak pembeli menjadi `RETURNED`. Setelah itu paket dikirim ulang (pembeli membayar ongkir di muka lewat WhatsApp, jadi `shipping_payment = paid` dan resi baru wajib berbeda), atau dana dikembalikan setelah dipotong ongkir pergi-pulang. Dana kembali: `restock` default menyala dari `PAID`, `PROCESSING`, `RETURNED` (barang masih atau sudah kembali di toko) dan mati dari `SHIPPED`, `COMPLETED`. Jumlah yang kembali = jumlah bersih yang benar-benar dipotong untuk pesanan itu (`stock_movements`, reason `return`).

## 5. API katalog

Publik (tanpa login): `GET /categories`, `GET /sizes`, `GET /products?category=&kind=&grade=&note=&q=`, `GET /products/:id-atau-slug`.

Admin (owner, admin): `GET|POST /admin/products`, `GET|PATCH /admin/products/:id`, `PATCH /admin/products/:id/rates` (tarif semua wangian), `PUT /admin/products/:id/sizes` (ukuran khusus), `POST /admin/products/:id/scents` (+ tarif, kombinasi otomatis), `POST /admin/products/:id/variants/generate`, `POST /admin/products/:id/variants` (produk umum), `PATCH /admin/scents/:id` (nama, tarif, aktif, bibit habis), `PATCH /admin/variants` (harga khusus/aktif, banyak sekaligus), `GET|POST /admin/sizes`, `PATCH /admin/sizes/:id`.

Foto (owner, admin): `POST /admin/products/:id/images` (`url` = link CDN, `scent_id` opsional, `sort_order` 0 = sampul), `PATCH /admin/images/:id`, `DELETE /admin/images/:id`. Upload file langsung ke storage/CDN (mis. Cloudflare R2 / Cloudinary); backend hanya menyimpan link.

Stok (owner, admin, warehouse): `POST /admin/inventory/adjustments` (`mode: set|add` → `[{variant_id, stock, reserved, available}]`), `GET /admin/inventory/movements?variant_id=`. Layar produk admin (`GET /admin/products/:id`) menampilkan `stock`, `reserved`, `available` per varian.

Pembeli: `GET /shipping/options` (publik: daftar provinsi dan pilihan kirim beserta wilayahnya), `POST /orders` (checkout; `expected_total` opsional → 409 kalau harga berubah), `GET /orders`, `GET /orders/:id` (ID atau nomor SP), `PUT /orders/:id/cancel`, `POST /orders/:id/pay`, `POST /orders/:id/pay/check`.

Pesanan staf (`/admin/orders`). Server mengirim `actions`, yaitu aksi yang boleh untuk peran dan status pesanan saat itu; aksi yang sudah tidak berlaku (layar lama, klik ganda) dijawab 409, peran yang tidak boleh dijawab 403.

- **Baca** (owner, admin, warehouse, cs): `GET /admin/orders?status=PAID,PROCESSING&q=&limit=&offset=`, `GET /admin/orders/counts`, `GET /admin/orders/:id` (pembeli, pembayaran, riwayat, `actions`).
- **Pemenuhan** (owner, admin, warehouse): `POST /admin/orders/:id/process`, `POST …/ship` `{courier, tracking_number, shipping_payment?}`, `PATCH …/shipping` `{courier, tracking_number}`, `POST …/return` `{note?}`, `POST …/complete`, `PATCH …/delivery` `{delivery_method: "pickup"}`.
- **Uang** (owner, admin): `POST …/cancel` `{reason}` (hanya belum bayar; halaman DOKU ikut ditutup), `POST …/refund` `{amount, note, restock?}`.

## 5b. Pembayaran (DOKU Checkout)

```
FE: POST /orders (checkout, stok di-reserve)          → order PENDING_PAYMENT (expires_at = +24 jam)
FE: POST /orders/:id/pay                               → {payment: {checkout_url, reference_id, expires_at, status}}
     (idempoten: selama halaman Checkout masih aktif, checkout_url yang sama dikembalikan)
FE: redirect ke checkout_url → pembeli bayar di halaman DOKU Checkout (VA/QRIS/e-wallet, sesuai dashboard DOKU)
DOKU → POST /api/v1/webhooks/doku (header Signature = HMACSHA256 atas Client-Id, Request-Id, Request-Timestamp,
     Request-Target = path webhook, Digest = SHA256 body)
     → notifikasi disimpan di payment_events (dedup) → status dicek ulang: GET /orders/v1/status/{invoice}
     → SUCCESS + nominal cocok → payment PAID, order PAID (stok terpotong)
FE: kembali ke CHECKOUT_SUCCESS_URL?order=SP… (frontend /pembayaran)
     → POST /orders/:id/pay/check sekali (status dicek langsung ke DOKU), lalu polling GET /orders/:id
```

- **Kolom `payments` untuk DOKU:** `reference_id` = `order.invoice_number` (nomor pesanan + `P` + nomor percobaan 2 digit, mis. `WEB261116A1B2C3D4P01`; alfanumerik ≤30 karakter supaya aman untuk kartu kredit & KKI), `provider_session_id` = token_id, `provider_payment_request_id` = Request-Id saat create (dibutuhkan API cancel), `checkout_url` = payment.url, `payment_method`/`payment_channel` = service & channel DOKU (mis. `VIRTUAL_ACCOUNT` / `VIRTUAL_ACCOUNT_BRI`).
- **Isi notifikasi tidak dipercaya.** Signature header diverifikasi (Client-Id harus milik kita), lalu status dan nominal selalu diambil dari Check Status DOKU. Nominal ≠ `orders.total` → payment `FAILED`. Notifikasi SUCCESS yang statusnya di DOKU belum lunas dicek ulang 2× (jeda 2 detik), lalu dijawab 503; rekonsiliasi berikutnya juga mengecek payment yang punya notifikasi belum terproses. `FAILED` tidak menutup payment (pembeli masih bisa mencoba lagi di halaman yang sama). Invoice yang bukan milik toko (notifikasi uji) dijawab 200 dan hanya dicatat.
- **Kedaluwarsa:** halaman Checkout dibuat dengan `payment_due_date` = batas bayar order (dibatasi `PAYMENT_SESSION_MAX_TTL`). Loop tiap 5 menit (`ReconcileAndExpire`) mengecek payment PENDING > 10 menit (notifikasi terlewat). Untuk order yang lewat batas bayar, halaman Checkout-nya **ditutup dulu**, baru order `EXPIRED` dan reservasi dilepas. Pembeli/staf yang membatalkan order juga menutup halamannya.
- **Batasan cancel DOKU:** API cancel hanya untuk VA & QRIS (fitur *Order Cancellation* harus dinyalakan di dashboard). Untuk e-wallet/kartu, atau kalau pembeli belum memilih channel, payment ditutup di sisi kita dan link DOKU habis sendiri pada batas waktunya. Kalau pembeli tetap membayar lewat link itu, notifikasinya diproses sebagai pembayaran telat.
- **Pembayaran telat** (uang masuk setelah order kedaluwarsa/batal): order tetap diterima sebagai `PAID`, stok dipotong tanpa menyentuh reservasi order lain. Jejaknya terlihat di order (status `PAID` dengan `cancelled_at` terisi), di riwayat (`late_paid`), dan di log server. Pembayaran ganda untuk order yang sudah lunas atau sudah dikembalikan dananya → payment `FAILED` "pembayaran ganda" + catatan `duplicate_payment` di riwayat (tampil di halaman staf); uangnya dikembalikan manual.
- **Cek bayar** (`POST /orders/:id/pay/check`): halaman hasil bayar tidak perlu menunggu webhook (yang tidak pernah sampai ke localhost). Halaman Checkout yang masih PENDING dicek ke DOKU dengan langkah yang sama seperti rekonsiliasi; notifikasi yang tadinya dijawab 503 ikut ditandai selesai. Hanya pemilik pesanan, maks 20 per menit per IP.
- **Env:** `DOKU_CLIENT_ID`, `DOKU_SECRET_KEY`, `CHECKOUT_SUCCESS_URL` (HTTPS; http hanya localhost), opsional `DOKU_IS_PRODUCTION` (default false), `DOKU_API_URL`, `PAYMENT_SESSION_MAX_TTL`. Lihat `.env.example`.
- **Ongkir:** tidak lewat DOKU → `shipping_fee = 0` (lihat §3 no. 6).

## 6. Belum ada (tambahkan sebagai migrasi baru saat dibutuhkan)

| Fitur | Yang perlu ditambah |
|---|---|
| Harga reseller | tabel level reseller + kolom di `users`; harga di `catalog` |
| Voucher / flash sale | tabel voucher/promo + kolom diskon di `orders` (CHECK total ikut berubah) |
| Alamat tersimpan | tabel alamat per user; checkout tetap menyalin alamat ke order |
| Audit log | tabel log perubahan oleh staf |
| Stok banyak toko/gudang | tabel lokasi + stok per lokasi (pindahkan `variants.stock`) |
| Lacak resi otomatis (BinderByte/Biteship) | job atau webhook agregator yang menulis `order_events` (mis. `shipping_updated`) |
| Ongkir prabayar lewat DOKU (Biteship/RajaOngkir) | tarif & area saat checkout, `shipping_fee` > 0, `shipping_payment = paid` |
| Pesan WhatsApp otomatis | `WhatsAppCloudNotifier` untuk `notify.Notifier` + template yang disetujui Meta |

Uang dana kembali ditransfer manual (dashboard DOKU atau transfer bank); sistem mencatat jumlah, alasan, dan pelakunya.

## 7. Menerapkan ke database

Lihat [`migrations/README.md`](../../migrations/README.md).

- **DB baru:** `go run ./cmd/migrate up`, lalu `go run ./seed` dan `go run ./seed -admin`.
- **DB dev lama (dibuat dari `docs/schema/schema.sql` / schema v3 26 tabel):** tidak cocok dengan schema ini — buat database baru, lalu `up` + seed.
- **Perubahan schema berikutnya:** migrasi baru `0000N_*.sql` (expand → backfill → contract untuk perubahan destruktif). Migrasi yang sudah diterapkan tidak boleh diubah.
