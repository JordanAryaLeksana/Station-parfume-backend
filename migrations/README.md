# Migrasi database (goose)

Schema PostgreSQL dikelola dengan [goose](https://github.com/pressly/goose) v3.
File `*.sql` di folder ini di-embed ke binary, jadi tidak perlu install CLI goose.

| File | Isi |
|---|---|
| `00001_init.sql` | Schema awal sesuai kebutuhan sekarang: 15 tabel, FK, CHECK, partial index. Penjelasan & ERD: [`docs/schema/README.md`](../docs/schema/README.md) |
| `00002_payments_midtrans.sql` | Gateway pindah ke Midtrans Snap: `payments.provider` boleh `midtrans` (default), `xendit` tetap diizinkan untuk baris uji lama |
| `00003_payments_doku.sql` | Gateway pindah ke DOKU Checkout: `payments.reference_id` jadi `VARCHAR(64)` (invoice DOKU = nomor pesanan + `P` + nomor percobaan), `provider` boleh `doku` (default); `midtrans`/`xendit` tetap diizinkan untuk baris lama |
| `00004_audience_occasions.sql` | Parfum mendapat `products.audience` (pria/wanita/unisex) dan `products.occasions` (array JSON momen; berisi `ibadah` = cocok untuk ibadah). Produk umum tidak boleh punya keduanya (CHECK) |
| `00005_order_delivery.sql` | Tahap 4: `orders.delivery_method` (courier/pickup), `courier`, `shipping_payment` (cod/free/paid), `cod_agreed_at`, `tracking_number`, waktu dikemas/kembali/dana dikembalikan, `refund_amount`; status baru `RETURNED` (paket kembali ke toko); CHECK pickup tanpa kurir, kirim wajib beralamat, jumlah dana ≤ total. Tabel `order_events` (riwayat pesanan untuk staf) |
| `00006_scent_out_of_stock.sql` | `scents.out_of_stock`: bibit wangian sedang habis. Parfumnya tetap tampil di website sebagai stok habis dan tidak bisa dibeli. `scents.is_active = false` tetap berarti disembunyikan |
| `00007_product_texts_edited.sql` | `products.texts_edited_at`: terisi setelah teks produk diubah dari halaman admin. Seeder tidak menimpa teks produk yang bertanda ini, kecuali dengan `-timpa-teks` |
| `00008_product_seed_managed.sql` | `products.seed_managed`: `true` untuk produk dari CSV (semua baris lama), `false` untuk produk yang dibuat dari halaman admin. Seeder hanya mengarsipkan produk yang bertanda `true` |
| `00009_product_removed.sql` | `products.removed_at`: terisi saat produk dihapus dari halaman admin (`DELETE /admin/products/:id`). Produknya diarsipkan, dan seeder tidak memunculkannya lagi walaupun barisnya masih ada di CSV |

## Perintah

Koneksi dari env yang sama dengan server: `DATABASE_URL`, atau `DB_HOST`/`DB_PORT`/`DB_USER`/`DB_PASSWORD`/`DB_NAME` (+ `DB_SSLMODE`, `DB_TIMEZONE`). `.env` dibaca otomatis kalau ada.

```bash
go run ./cmd/migrate status      # daftar migrasi & mana yang sudah diterapkan
go run ./cmd/migrate up          # terapkan semua yang belum (tiap migrasi 1 transaksi)
go run ./cmd/migrate version     # versi database vs versi kode
go run ./cmd/migrate down -yes   # batalkan SATU migrasi terakhir (bisa menghapus data)
```

Di Docker image: `./migrate up`.

- **Server tidak menjalankan migrasi.** Saat start, server hanya mengecek versi: database yang belum dimigrasi atau ketinggalan → server menolak start dengan pesan `jalankan dulu: go run ./cmd/migrate up`. Database yang lebih baru dari kode (mis. setelah rollback deploy) hanya diberi peringatan.
- `./seed` juga menolak database yang belum dimigrasi.
- Dua proses `up` bersamaan aman: goose memakai advisory lock PostgreSQL.

## Database dev lama

Database yang dulu dibuat manual dari `docs/schema/schema.sql` (schema v3, 26 tabel) tidak cocok dengan `00001`. Buat database baru, lalu:

```bash
go run ./cmd/migrate up
go run ./seed            # kategori, ukuran, wangian & tarif, produk umum
go run ./seed -admin     # akun owner dari ADMIN_NAME / ADMIN_EMAIL / ADMIN_PASSWORD
```

## Membuat migrasi baru

1. Buat file `0000N_deskripsi_singkat.sql` (nomor berikutnya, 5 digit):
   ```sql
   -- +goose Up
   ALTER TABLE ...;

   -- +goose Down
   ALTER TABLE ...;
   ```
2. **Jangan pernah mengubah migrasi yang sudah diterapkan di database mana pun** (termasuk dev orang lain). Perbaikan = migrasi baru.
3. Perubahan destruktif (hapus/rename kolom) dipecah: *expand* (tambah kolom baru, kode menulis keduanya) → deploy → backfill → *contract* (hapus kolom lama) di migrasi berikutnya.
4. `CREATE INDEX CONCURRENTLY` tidak bisa di dalam transaksi: beri `-- +goose NO TRANSACTION` di file tersendiri.
5. Fungsi/trigger yang berisi `;` dibungkus `-- +goose StatementBegin` … `-- +goose StatementEnd`.
6. Sesuaikan struct GORM di `src/repository/` (tag hanya untuk mapping; jangan `AutoMigrate`).
