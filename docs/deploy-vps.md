# Deploy ke VPS sendiri

Panduan langkah demi langkah untuk menjalankan backend dan website (frontend) Station
Parfume di satu VPS dengan Docker Compose dan HTTPS otomatis. Image api dan website dibangun
CI di GitHub dan disimpan di GitHub Container Registry (GHCR); VPS hanya menarik image jadi,
tanpa build. Semua perintah di sini sudah diuji lokal (lihat
[Hasil uji](#hasil-uji-lokal-2026-11-11), [Hasil uji website](#hasil-uji-lokal-website-2026-12-11)
dan [Hasil uji GHCR](#hasil-uji-lokal-ghcr-2026-12-15)).

> **Pembayaran live** baru bisa setelah akun DOKU terverifikasi (production). Sebelum itu
> server tetap bisa di-deploy dengan key SANDBOX DOKU, atau tanpa key sama sekali
> (endpoint bayar & webhook menjawab 503).

## Ringkasan perintah

Semua dijalankan dari folder repo di VPS (`~/Station-parfume-backend`).

| Perintah | Fungsi |
|---|---|
| `deploy/update.sh` | Deploy pertama **dan** setiap update: backup → tarik image → migrasi → ganti api → ganti web → hapus image lama |
| `deploy/compose.sh ps` | Status semua container |
| `deploy/compose.sh logs -f --tail 100 api` | Log api (ganti `api` dengan `web`, `caddy`, `db`, `redis`, `migrate`) |
| `deploy/compose.sh up -d` | Terapkan perubahan `deploy/.env.prod` |
| `deploy/backup.sh` | Backup database sekarang |

## Gambaran

```
Internet ──80/443 (IPv4)──▶ caddy ──WEB_DOMAIN──▶ web:3000 (website Next.js)
                            HTTPS otomatis            │ masuk/daftar & katalog
                            Let's Encrypt             ▼
                                  └────API_DOMAIN──▶ api:8080 ──▶ db    (Postgres 17, volume db-data)
                                                              └──▶ redis (Redis 7, password, AOF, volume redis-data)
www.WEB_DOMAIN: dialihkan Caddy ke WEB_DOMAIN
migrate: jalan sekali setiap deploy, sebelum api start (image yang sama dengan api)

GitHub master (semua cek CI hijau) ──build──▶ GHCR ──docker pull (update.sh)──▶ VPS
  repo backend  → ghcr.io/<akun>/station-parfume-api:<7 huruf SHA> dan :latest
  repo frontend → ghcr.io/<akun>/station-parfume-web:<7 huruf SHA> dan :latest
```

- Satu VPS, semua service di Docker Compose (`deploy/docker-compose.prod.yml`).
- VPS tidak pernah build. Image dibangun job **Publish image** di CI masing-masing repo,
  hanya dari `master` dan hanya setelah semua cek hijau. VPS cukup punya repo backend
  (folder `deploy/`); repo frontend tidak perlu ada di VPS.
- **Hanya Caddy** yang membuka port ke internet. web, api, db, dan redis hanya ada di
  jaringan internal Docker `172.30.10.0/24`.
- Server website memanggil api langsung lewat jaringan internal (`http://api:8080`) dan
  meneruskan IP pembeli dari Caddy, jadi batas login tetap per pembeli. Browser pembeli
  memanggil api lewat `API_DOMAIN`.
- Container web, api & migrate: user non-root, filesystem read-only, tanpa capability Linux.
  web hanya boleh menulis ke cache gambarnya (volume `web-cache`) dan `/tmp`.

| File | Isi |
|---|---|
| `deploy/docker-compose.prod.yml` | Definisi service caddy, web, api, migrate, db, redis. Image api dan web diambil dari `IMAGE_REGISTRY` dengan tag `API_TAG` / `WEB_TAG` |
| `Dockerfile` (repo ini) | Image api: binary server, migrate, seed + CSV seed |
| `Dockerfile` di repo frontend | Image website (Next.js standalone) |
| `.github/workflows/ci.yml` di kedua repo | Cek setiap PR; job **Publish image** di `master` membangun image dan push ke GHCR |
| `deploy/Caddyfile` | `WEB_DOMAIN` → `web:3000` (www dialihkan ke `WEB_DOMAIN`), `API_DOMAIN` → `api:8080`, HTTPS otomatis, kompresi |
| `deploy/.env.prod.example` | Contoh env production. Salinannya `deploy/.env.prod` berisi secret (di `.gitignore`) |
| `deploy/update.sh` | Deploy/update aman |
| `deploy/compose.sh` | `docker compose` dengan file & env production |
| `deploy/backup.sh` | `pg_dump` terkompresi ke `deploy/backups/`, disimpan 14 hari |

## 0. Image di GHCR (sekali, di GitHub)

Job **Publish image** di `.github/workflows/ci.yml` kedua repo:
- jalan di `master` saja (setelah merge, atau tombol *Run workflow* di tab *Actions* → *CI*),
  tidak pernah di pull request;
- baru jalan setelah semua job cek hijau;
- memberi dua tag: 7 huruf pertama SHA commit (untuk rollback) dan `latest` (yang ditarik
  `update.sh`);
- masuk ke GHCR dengan `GITHUB_TOKEN` bawaan Actions, tanpa token buatan sendiri.

**1. Variable website (repo frontend).** Alamat API, alamat website dan nomor WhatsApp
ditanam ke JavaScript saat build, jadi diisi di GitHub, bukan di VPS: repo frontend →
*Settings* → *Secrets and variables* → *Actions* → tab *Variables* → *New repository
variable*. Isinya tampil di website, jadi cukup *Variables*, bukan *Secrets*.

| Variable | Isi |
|---|---|
| `NEXT_PUBLIC_API_BASE_URL` | `https://api.tokoanda.com/api/v1` |
| `NEXT_PUBLIC_SITE_URL` | `https://tokoanda.com` (tanpa `/` di akhir; canonical, sitemap, robots.txt, pratinjau tautan) |
| `NEXT_PUBLIC_WHATSAPP_NUMBER` | Nomor WhatsApp toko, mis. `6281234567890` (tanpa `+` dan spasi). Kosong = tombol WhatsApp di website hilang |

Dua yang pertama wajib: tanpa itu job Publish image berhenti dengan nama variable-nya.
Karena itu image api bisa dibuat kapan saja, sedangkan image web baru bisa dibuat setelah
domain ada. Setelah mengubah salah satunya: *Actions* → *CI* → *Run workflow* di repo
frontend, tunggu hijau, lalu `deploy/update.sh` di VPS.

**2. Jadikan paket public** (sekali, setelah Publish image pertama di tiap repo): profil
GitHub → tab *Packages* → `station-parfume-api` (lalu `station-parfume-web`) → *Package
settings* → *Danger Zone* → *Change visibility* → *Public*. Public berarti VPS tidak butuh
token dan penyimpanannya gratis. Isinya sama dengan repo yang memang public: tanpa `.env`,
tanpa secret.

**3. Cek dari mesin mana pun, tanpa login** (nama akun huruf kecil semua):

```bash
docker pull ghcr.io/<akun>/station-parfume-api:latest
docker pull ghcr.io/<akun>/station-parfume-web:latest
```

## 1. Kebutuhan

- **VPS** Ubuntu 24.04 LTS, 2 vCPU, **2 GB RAM** (4 GB lebih lega), SSD 25–40 GB, prosesor
  x86-64 (`uname -m` = `x86_64`). Lokasi Jakarta atau Singapura supaya dekat dengan pembeli.
  - Saat jalan semua container memakai ±240 MB RAM (lihat hasil uji). Build tidak di VPS,
    jadi tidak ada cache build yang memakan disk. Swap 2 GB tetap dipasang sebagai cadangan
    (langkah 2).
  - Image dibangun runner GitHub untuk `linux/amd64`. VPS ARM (`aarch64`) belum didukung.
- **Domain website**, mis. `tokoanda.com` (dengan `www.tokoanda.com`), dan **subdomain untuk
  API**, mis. `api.tokoanda.com`, plus akses ke pengaturan DNS-nya.
- **Image di GHCR** sudah ada dan public (bagian 0).
- Akses repo backend dari VPS: satu deploy key read-only (langkah 4).

## 2. Siapkan VPS (sekali)

**User non-root + login SSH key.** Login sebagai root dari panel penyedia, lalu:

```bash
adduser deploy                 # buat password sementara
usermod -aG sudo deploy
```

Salin SSH key ke user `deploy`:
- Kalau root sudah login dengan SSH key: `rsync --archive --chown=deploy:deploy ~/.ssh /home/deploy` (di VPS, sebagai root).
- Kalau belum: `ssh-copy-id deploy@IP_VPS` dari laptop.

Lalu coba login sebagai `deploy` di terminal baru: `ssh deploy@IP_VPS`.

Setelah login dengan key **berhasil**, matikan login password & root. Nama file `00-`
supaya menang dari `50-cloud-init.conf` bawaan penyedia (sshd memakai nilai pertama
yang ditemukan).

```bash
sudo tee /etc/ssh/sshd_config.d/00-station-parfume.conf >/dev/null <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
EOF
sudo sshd -t && sudo systemctl restart ssh
```

Jangan tutup sesi SSH lama sebelum login baru terbukti berhasil.

**Update otomatis, zona waktu, firewall:**

```bash
sudo apt update && sudo apt full-upgrade -y
sudo apt install -y unattended-upgrades && sudo dpkg-reconfigure -plow unattended-upgrades
sudo timedatectl set-timezone Asia/Jakarta    # jadwal cron backup memakai WIB

sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw allow 443/udp                        # HTTP/3
sudo ufw enable
```

> **Penting:** port yang di-publish Docker **melewati aturan ufw**. Karena itu di compose
> hanya Caddy yang punya `ports:`. **Jangan pernah menambahkan `ports:` ke db, redis, atau
> api**, karena database/redis langsung terbuka ke internet.

**Docker Engine + Compose:** ikuti panduan resmi
<https://docs.docker.com/engine/install/ubuntu/>, bagian *Install using the apt repository*.
Lalu:

```bash
sudo usermod -aG docker deploy    # logout lalu login lagi
docker compose version            # cek terpasang
```

Anggota grup `docker` setara root. Jadi hanya user `deploy` yang dimasukkan, dan login
SSH-nya hanya pakai key.

**Swap 2 GB** (cadangan saat memori penuh sesaat, supaya kernel tidak mematikan container):

```bash
sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```

## 3. DNS

- Buat tiga record **A** ke IP publik (IPv4) VPS: `tokoanda.com`, `www.tokoanda.com`, dan
  `api.tokoanda.com`.
- **Jangan buat record AAAA (IPv6)** untuk ketiganya. Hapus juga AAAA bawaan penyedia
  domain kalau ada.
  - Caddy sengaja hanya dibuka di IPv4.
  - Lewat IPv6, Docker meneruskan koneksi melalui proxy-nya sendiri. Akibatnya semua
    pengunjung IPv6 terlihat ber-IP sama (`172.30.10.1`) dan berbagi batas rate limit login
    (terbukti saat uji).
  - Pengunjung dari jaringan IPv6 tetap bisa masuk lewat IPv4.
- Cek dengan `dig +short tokoanda.com www.tokoanda.com api.tokoanda.com`: ketiganya harus
  IP VPS. `dig +short AAAA tokoanda.com` harus kosong, begitu juga untuk www dan api.
  Tunggu sampai benar sebelum langkah 5, karena Caddy butuh DNS ini untuk mengambil
  sertifikat HTTPS.

## 4. Ambil kode & isi env

**Deploy key read-only untuk repo backend** (VPS hanya bisa membaca repo, tidak bisa
push). Repo frontend tidak perlu di VPS: website datang sebagai image dari GHCR.

```bash
ssh-keygen -t ed25519 -f ~/.ssh/station_parfume_backend -N '' -C deploy-vps-backend
cat ~/.ssh/station_parfume_backend.pub
```

1. Tempel isinya di GitHub → repo backend → *Settings* → *Deploy keys* → *Add deploy key*.
   Biarkan *Allow write access* **tidak** dicentang.
2. Beri key itu nama host sendiri, lalu clone repo backend di home:

```bash
cat >> ~/.ssh/config <<'EOF'
Host github-backend
  HostName github.com
  IdentityFile ~/.ssh/station_parfume_backend
  IdentitiesOnly yes
EOF
chmod 600 ~/.ssh/config
git clone git@github-backend:<akun>/Station-parfume-backend.git ~/Station-parfume-backend
cd ~/Station-parfume-backend
```

**Isi env production.** Empat secret dibuat acak langsung ke file, tanpa tampil di layar:

```bash
cp deploy/.env.prod.example deploy/.env.prod
chmod 600 deploy/.env.prod
for v in DB_PASSWORD REDIS_PASSWORD JWT_SECRET JWT_REFRESH_SECRET; do
  sed -i "s|^$v=.*|$v=$(openssl rand -hex 32)|" deploy/.env.prod
done
nano deploy/.env.prod
```

Yang wajib diganti di `nano`:

| Variabel | Isi |
|---|---|
| `WEB_DOMAIN` | `tokoanda.com` (tanpa `https://` dan tanpa `www`) |
| `API_DOMAIN` | `api.tokoanda.com` (tanpa `https://`) |
| `FRONTEND_URL` | `https://tokoanda.com` |
| `CORS_ALLOWED_ORIGINS` | Semua domain frontend, mis. `https://tokoanda.com,https://www.tokoanda.com` |
| `IMAGE_REGISTRY` | `ghcr.io/` + nama akun GitHub pemilik repo, **huruf kecil semua**, mis. `ghcr.io/namaakun` |
| `GOOGLE_REDIRECT_URL` | `https://api.tokoanda.com/api/v1/auth/google/callback` |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Dari Google Cloud Console (boleh kosong dulu) |
| `DOKU_CLIENT_ID` / `DOKU_SECRET_KEY` / `DOKU_IS_PRODUCTION` | Dari dashboard DOKU → Settings → Account → API Keys (boleh kosong dulu). Key dari sandbox.doku.com + `false`; key dari dashboard production + `true`. Jangan dicampur |
| `CHECKOUT_SUCCESS_URL` | Halaman hasil bayar frontend (HTTPS), mis. `https://tokoanda.com/pembayaran` |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USERNAME` / `SMTP_PASSWORD` / `SMTP_FROM` | Akun SMTP untuk email "Lupa kata sandi" (boleh kosong dulu: halaman itu mengarahkan pembeli ke WhatsApp). Port `587` (STARTTLS) atau `465`. `SMTP_FROM` cukup alamatnya, mis. `noreply@tokoanda.com` |

Aturan file: tanpa `$`, spasi, atau tanda kutip di nilai, dan komentar di baris sendiri.

`API_TAG` dan `WEB_TAG` biarkan `latest` (build terakhir dari `master`); keduanya hanya
diubah untuk rollback (bagian 9). Alamat API, alamat website dan nomor WhatsApp yang
tampil di website **tidak** diisi di sini, tetapi di variable GitHub repo frontend (bagian 0).

> `deploy/.env.prod` dan `deploy/backups/` tidak ikut git. **Jangan jalankan
> `git clean -x`** di VPS, karena perintah itu menghapus keduanya.

## 5. Jalankan pertama kali

```bash
deploy/update.sh
```

Tarikan pertama ±1–2 menit (image api, web, Postgres, Redis, Caddy). Di akhir, `ps` harus
menunjukkan `api`, `db`, `redis`, `web` **healthy** dan `caddy` **Up**. Lalu:

```bash
curl https://api.tokoanda.com/readyz
# {"status":"ok","checks":{"database":"ok","redis":"ok"}}
curl -sI https://www.tokoanda.com | head -3
# HTTP/2 301, location: https://tokoanda.com/
```

Buka `https://tokoanda.com` di browser. Katalog masih kosong sampai langkah 6.

Swagger `/docs` sengaja mati di production (404).

## 6. Isi data awal

**Katalog** dari CSV yang ada di dalam image. Jalankan sekali di awal. Menjalankan ulang
aman: kolom kosong tidak mengubah apa-apa, harga yang sudah ada (tarif per ml, harga botol,
harga khusus, harga produk umum) tidak ditimpa, dan teks produk yang sudah diubah dari halaman
admin dilewati. Kolom lain yang **terisi** (kategori, `aktif`, stok produk umum, dan teks produk
yang belum pernah diubah admin) tetap diterapkan (lihat `seed/README.md`).

```bash
deploy/compose.sh run --rm --no-deps --entrypoint /app/bin/seed api -dry-run   # cek dulu, tidak menyimpan
deploy/compose.sh run --rm --no-deps --entrypoint /app/bin/seed api            # simpan
```

**Akun owner.** Password diketik dan tidak tersimpan di file maupun riwayat shell:

```bash
read -rp 'Nama owner: ' ADMIN_NAME; read -rp 'Email owner: ' ADMIN_EMAIL
read -rsp 'Password owner (min 8): ' ADMIN_PASSWORD; echo
export ADMIN_NAME ADMIN_EMAIL ADMIN_PASSWORD
deploy/compose.sh run --rm --no-deps --entrypoint /app/bin/seed -e ADMIN_NAME -e ADMIN_EMAIL -e ADMIN_PASSWORD api -admin
unset ADMIN_PASSWORD
```

Output `owner: dibuat`. Login staf di `POST https://api.tokoanda.com/api/v1/auth/login/admin`.

## 7. Sambungkan layanan luar

| Layanan | Yang diisi |
|---|---|
| Website | Sudah jalan di VPS ini (service web), dengan nilai `NEXT_PUBLIC_*` dari variable GitHub repo frontend (bagian 0). Domain website harus ada di `CORS_ALLOWED_ORIGINS`, persis termasuk `https://` dan `www` |
| Google Cloud Console → Credentials → OAuth client | *Authorized redirect URIs* = nilai `GOOGLE_REDIRECT_URL`, persis. Tombol "Lanjut dengan Google" di website baru muncul setelah ketiga `GOOGLE_*` dan `FRONTEND_URL` terisi lalu `deploy/compose.sh up -d`, tanpa build ulang |
| Dashboard DOKU → Settings → Payment Settings | *Notification URL* = `https://api.tokoanda.com/api/v1/webhooks/doku` untuk setiap channel yang aktif (VA, QRIS, e-wallet, kartu), atau satu Webhook untuk semua channel. Path harus persis, karena ikut dihitung di signature. Sandbox dan production punya pengaturan masing-masing |
| Dashboard DOKU → Settings → Checkout | *Expired Notification* ON dengan URL yang sama; *Order Cancellation* ON (supaya VA/QRIS bisa dibatalkan saat order batal/kedaluwarsa); metode bayar yang tampil di halaman Checkout |
| Penyedia SMTP | Verifikasi domain pengirim (catatan SPF dan DKIM di DNS) sesuai petunjuk penyedia, supaya email kata sandi tidak masuk spam. Uji dengan meminta tautan di halaman lupa kata sandi untuk akun pembeli sendiri |

Setiap selesai mengubah `deploy/.env.prod`:

```bash
deploy/compose.sh up -d     # container yang env-nya berubah dibuat ulang
```

## 8. Update ke versi baru

1. Merge PR ke `master` di repo yang berubah, lalu tunggu job **Publish image** di tab
   *Actions* hijau. Kalau kedua repo berubah, tunggu keduanya.
2. Di VPS:

```bash
cd ~/Station-parfume-backend && git pull
deploy/update.sh
curl -fsS https://api.tokoanda.com/readyz
```

`git pull` hanya mengambil perubahan folder `deploy/` dan panduan ini; kode api dan
website datang lewat image.

`update.sh` menjalankan langkah berikut berurutan:
1. Backup database.
2. Menarik image api dan web dari GHCR (tag `API_TAG` / `WEB_TAG`, biasanya `latest`).
3. Migrasi database dengan image baru.
4. Mengganti container api.
5. Setelah api sehat, mengganti container web.
6. Menghapus image lama yang tidak terpakai (`docker image prune -f`).

**Kalau langkah 1–3 gagal, api dan web yang sedang jalan tidak disentuh** (terbukti dengan
migrasi rusak dan dengan tag image yang tidak ada saat uji). Saat api atau web diganti,
bagian itu tidak bisa diakses beberapa detik (Caddy menjawab 502), karena masing-masing
hanya satu container. Container yang image-nya tidak berubah tidak dibuat ulang.

`deploy/Caddyfile` berubah? Jalankan `deploy/compose.sh restart caddy`, karena Caddy
membaca file itu hanya saat start.

> Jangan update dengan `deploy/compose.sh pull` lalu `deploy/compose.sh up -d`. Compose
> membuat ulang api **sebelum** menunggu migrasi, jadi kalau migrasi gagal api ikut mati
> (terbukti saat uji).

**Kalau `update.sh` berhenti di langkah migrasi:**
- api lama tetap melayani.
- Perbaiki migrasinya, atau kembali ke versi sebelumnya (bagian 9).
- Sampai itu beres, jangan jalankan `deploy/compose.sh up -d`. Tag image `latest` sudah
  menunjuk ke versi baru yang gagal, jadi `up -d` akan mencoba memakainya.

## 9. Rollback (kembali ke versi sebelumnya)

Setiap versi yang pernah dipublikasikan tetap ada di GHCR dengan tag 7 huruf SHA commit-nya.
Cari tag versi yang mau dipakai di GitHub: tab *Actions* (run CI yang hijau di `master`,
7 huruf pertama commit-nya) atau profil → *Packages* → paketnya.

1. Isi tag itu di `deploy/.env.prod`: `API_TAG` untuk api, `WEB_TAG` untuk website.
2. Jalankan `deploy/update.sh`. Hanya container yang tag-nya berubah yang diganti.
3. Setelah masalahnya diperbaiki dan versi baru sudah dipublikasikan, kembalikan tag ke
   `latest` lalu `deploy/update.sh` lagi. Selama tag masih SHA, update berikutnya tidak
   ikut berpindah.
4. Image versi SHA itu tetap tersimpan karena masih punya tag. Hapus setelah kembali ke
   `latest`: `docker image rm ghcr.io/<akun>/station-parfume-api:<SHA>` (atau `-web`).

- **Kode lama tetap jalan dengan database yang sudah dimigrasi lebih baru.** Server mencatat
  `PERINGATAN schema`, dan `migrate up` tidak melakukan apa-apa (terbukti saat uji). Ini
  aman selama migrasi baru hanya *menambah* (tabel/kolom baru).
- Kalau migrasi baru *menghapus atau mengganti nama* kolom, ada dua pilihan:
  - batalkan migrasinya **sebelum** mengganti `API_TAG`, selagi image versi baru (yang punya
    file migrasinya) masih dipakai: `deploy/compose.sh run --rm migrate down -yes` (satu
    migrasi per perintah; bisa menghapus data);
  - atau pulihkan backup yang otomatis dibuat `update.sh` sebelum update (bagian 10).
    Data sejak update hilang.
- api dan website saling bergantung (website memanggil endpoint api). Mundurkan keduanya ke
  versi dari waktu yang sama kalau ragu.

## 10. Backup & restore

**Backup** ke `deploy/backups/station-parfume-YYYYMMDD-HHMMSS.sql.gz`:
- File berizin 600 dan folder 700.
- Backup yang lebih tua dari 14 hari dihapus otomatis. Ubah dengan `KEEP_DAYS=30 deploy/backup.sh`.

Jadwalkan harian jam 03.00 (`crontab -e`):

```
0 3 * * * /home/deploy/Station-parfume-backend/deploy/backup.sh >> /home/deploy/backup.log 2>&1
```

**Wajib salin backup ke luar VPS.** Kalau VPS rusak atau hilang, backup di dalamnya ikut
hilang. Pilihannya:
- unduh berkala ke laptop:
  `rsync -av deploy@IP_VPS:Station-parfume-backend/deploy/backups/ ./backup-station-parfume/`
- atau pakai `rclone` ke Google Drive/S3/R2 dari cron.

**Latihan restore (bulanan).** Restore ke database terpisah, jadi production tidak
terganggu:

```bash
F=$(ls -t deploy/backups/station-parfume-*.sql.gz | head -1)
gunzip -c "$F" | deploy/compose.sh exec -T db sh -c 'createdb -U "$POSTGRES_USER" restore_test && psql -v ON_ERROR_STOP=1 -q -o /dev/null -U "$POSTGRES_USER" -d restore_test'
deploy/compose.sh exec -T db sh -c 'psql -U "$POSTGRES_USER" -d restore_test -c "select count(*) from orders"'
deploy/compose.sh exec -T db sh -c 'dropdb -U "$POSTGRES_USER" restore_test'
```

**Pemulihan production dari backup.** Semua data sejak waktu backup **hilang**.

```bash
F=deploy/backups/station-parfume-YYYYMMDD-HHMMSS.sql.gz      # pilih file
deploy/compose.sh stop api
deploy/compose.sh exec -T db sh -c 'dropdb -U "$POSTGRES_USER" "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
gunzip -c "$F" | deploy/compose.sh exec -T db sh -c 'psql -v ON_ERROR_STOP=1 -q -o /dev/null -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
# ganti secret JWT: semua orang login ulang
for v in JWT_SECRET JWT_REFRESH_SECRET; do sed -i "s|^$v=.*|$v=$(openssl rand -hex 32)|" deploy/.env.prod; done
deploy/compose.sh up -d
```

Kenapa secret JWT diganti: ID user/pesanan yang dibuat setelah backup akan terpakai ulang,
dan token lama jangan sampai berlaku untuk akun lain. Setelah pulih, cek dashboard DOKU
untuk pembayaran sejak waktu backup. Pesanannya sudah tidak ada di database dan perlu
ditangani manual.

> **Jangan pernah `deploy/compose.sh down -v`** di production. `-v` menghapus volume
> database dan redis.

## 11. Log & pemantauan

- **Log:** `deploy/compose.sh logs -f --tail 100 api` (website: `web`), atau `--since 1h`.
  - Setiap container dibatasi 5 × 10 MB, jadi disk tidak penuh.
  - Log request berisi method, path (tanpa query string), status, durasi, IP pembeli, dan
    request ID.
  - Kalau frontend menampilkan header `X-Request-ID` saat error, lacak dengan
    `deploy/compose.sh logs api | grep <request-id>`.
  - Access log Caddy sengaja mati, karena URL bisa berisi kode login Google.
- **Uptime:** daftarkan `https://api.tokoanda.com/readyz` dan `https://tokoanda.com` di UptimeRobot atau Better Stack
  (paket gratis), cek tiap 5 menit, dengan notifikasi email/Telegram.
  - `503`: database atau redis bermasalah (isi JSON menunjukkan yang mana).
  - Tidak bisa diakses: server atau Caddy mati.
- **Disk:** `df -h` dan `docker system df`. Image lama sisa update dihapus otomatis oleh
  `update.sh` (langkah 6).

## 12. Perawatan rutin

| Kapan | Apa |
|---|---|
| Harian (otomatis) | Backup cron, `unattended-upgrades` |
| Setiap update | Tunggu Publish image hijau, lalu di VPS `git pull` repo backend, `deploy/update.sh`, cek `/readyz` dan website |
| Bulanan | Patch keamanan image: `deploy/compose.sh pull db redis caddy && deploy/compose.sh up -d`. Untuk api dan website: *Actions* → *CI* → *Run workflow* di kedua repo (build ulang dengan image dasar terbaru), tunggu hijau, lalu `deploy/update.sh`. Latihan restore. Salin backup ke luar VPS |

**Ganti secret:**
- **JWT:** ubah `JWT_SECRET`/`JWT_REFRESH_SECRET` lalu `deploy/compose.sh up -d`. Semua
  orang login ulang.
- **Redis:** ubah `REDIS_PASSWORD` lalu `up -d`.
- **Password database:** ganti dulu di Postgres
  (`deploy/compose.sh exec db psql -U <DB_USER> -d <DB_NAME> -c '\password <DB_USER>'`).
  Setelah itu isi nilai yang sama di `DB_PASSWORD`, lalu `up -d`. Mengubah env saja **tidak**
  mengganti password user yang sudah ada.

**Jangan:**
- naikkan versi mayor Postgres (17 → 18) dengan mengganti tag image. Data harus
  dipindah dengan dump/restore;
- `down -v`;
- tambahkan `ports:` ke db/redis/api/web;
- commit `deploy/.env.prod`.

## 13. Masalah umum

| Gejala | Penyebab & solusi |
|---|---|
| `update.sh` gagal di langkah 3 | Baca errornya; migrasi yang gagal sudah di-rollback otomatis. api lama tetap jalan. Lihat bagian 8 |
| Caddy tidak mendapat sertifikat | DNS A belum menunjuk ke VPS, atau port 80/443 tertutup (ufw / firewall panel penyedia). `deploy/compose.sh logs caddy` |
| Browser: error CORS, API menjawab 403 | Domain frontend belum ada di `CORS_ALLOWED_ORIGINS` (harus persis), lalu `up -d` |
| Login Google: `redirect_uri_mismatch` | `GOOGLE_REDIRECT_URL` tidak sama persis dengan di Google Cloud Console |
| Bayar / webhook menjawab 503 | Env DOKU kosong atau salah. Cari `PERINGATAN pembayaran` di log api |
| Webhook DOKU menjawab 401 | Client ID/Secret Key beda dengan dashboard yang mengirim (sandbox vs production), atau Notification URL di dashboard tidak sama persis dengan path `/api/v1/webhooks/doku` |
| Email "Lupa kata sandi" tidak sampai | Cari `PERINGATAN email` (pengaturan) dan `lupa kata sandi:` (gagal kirim) di log api. Halaman tetap menjawab "terkirim", supaya tidak membocorkan email mana yang terdaftar |
| `api` unhealthy | `curl https://api.tokoanda.com/readyz` menunjukkan database/redis mana yang mati |
| Banyak pembeli kena 429 bersamaan | Semua terlihat ber-IP sama. Cek `TRUSTED_PROXIES=172.30.10.0/24`, tidak ada record AAAA, dan web masih memakai `API_INTERNAL_BASE_URL=http://api:8080/api/v1` (di compose) |
| Website menjawab 502 | Container web sedang diganti (beberapa detik) atau tidak sehat: `deploy/compose.sh ps web` dan `deploy/compose.sh logs --tail 100 web` |
| Semua perintah `compose.sh` gagal dengan `isi WEB_DOMAIN di .env.prod` atau `isi IMAGE_REGISTRY di .env.prod` | `deploy/.env.prod` dibuat dari contoh lama. Salin kunci bagian Domain dan Image dari `deploy/.env.prod.example`, lalu isi. Kunci `NEXT_PUBLIC_*` dan `WEB_SOURCE` lama boleh dihapus |
| `update.sh` gagal di langkah 2 (tarik image): `not found` | Tag belum ada: job Publish image belum selesai atau gagal, atau `API_TAG` / `WEB_TAG` salah ketik. Cek tab *Actions* dan *Packages* |
| `update.sh` gagal di langkah 2: `denied` atau `unauthorized` | Paket masih private (bagian 0, langkah 2), atau `IMAGE_REGISTRY` tidak huruf kecil semua |
| Job Publish image gagal: `set the NEXT_PUBLIC_…` | Variable website belum diisi di repo frontend (bagian 0, langkah 1). Isi, lalu *Run workflow* |
| `exec format error` saat container start | VPS bukan x86-64 (`uname -m`). Image dibangun untuk `linux/amd64` |
| Tombol "Lanjut dengan Google" tidak muncul | Google belum aktif di api: `curl https://api.tokoanda.com/api/v1/auth/google/status` harus berisi `"enabled":true`. Isi ketiga `GOOGLE_*` dan `FRONTEND_URL`, lalu `deploy/compose.sh up -d` |
| `www.tokoanda.com` tidak terbuka atau sertifikatnya gagal | Record A `www` belum ada atau belum menunjuk ke VPS. `deploy/compose.sh logs caddy` |
| Foto yang diganti (nama file sama) masih tampil yang lama | Website menyimpan foto yang sudah diperkecil sampai 4 jam. Hapus salinannya: `deploy/compose.sh exec web rm -rf .next/cache/images` |

## Hasil uji lokal (2026-11-11)

Saat uji ini image masih dibangun di VPS. Sejak 2026-12-15 image ditarik dari GHCR (lihat
[Hasil uji GHCR](#hasil-uji-lokal-ghcr-2026-12-15)); hasil lain di bawah tetap berlaku.

Stack production dijalankan di mesin development dengan nama proyek terpisah
(`sp-prodtest`), port 18080/18443, `API_DOMAIN=localhost` (sertifikat lokal Caddy), dan
env hasil `.env.prod.example`. Setelah selesai, semuanya dihapus (`down -v`, image uji
dihapus).

| Cek | Hasil |
|---|---|
| Urutan start | db sehat → migrate `up 00001` exit 0 → redis sehat → api → caddy |
| `https://localhost:18443/readyz` | 200 `{"database":"ok","redis":"ok"}` lewat HTTP/2 |
| Port terbuka ke host | Hanya Caddy (80/443 tcp + 443 udp, IPv4). db, redis, api tidak punya port host |
| `/docs`, `/docs/openapi.yaml` | 404 (release) |
| HTTP → HTTPS | 308 |
| Header lewat Caddy | HSTS, `nosniff`, `X-Frame-Options`, CSP, `X-Request-ID`, `no-store`. Katalog dikompresi gzip |
| CORS | Origin asing 403, preflight origin terdaftar 204 |
| IP pembeli | Lewat IP LAN tercatat IP asli. `X-Forwarded-For` palsu diabaikan. Lewat IPv6 semua jadi `172.30.10.1`, karena itu Caddy dibatasi IPv4 dan sekarang IPv6 ditolak |
| Seed katalog & owner dari image | `-dry-run` OK, seed 587 varian, owner dibuat lewat `-e` tanpa file. Login owner 200 |
| Redis | Tanpa password ditolak (`NOAUTH`), AOF aktif. Token yang sudah logout tetap 401 setelah Redis restart |
| `server -healthcheck` | 0 saat sehat, 1 saat db dimatikan (`/readyz` 503), 0 lagi setelah db hidup |
| Hardening container | api: `nonroot`, read-only, `cap_drop ALL`, `no-new-privileges`. Caddy: hanya `NET_BIND_SERVICE` |
| `backup.sh` | Dump 16 tabel tanpa OWNER/GRANT, izin 600. Backup > 14 hari terhapus, file lain tidak |
| Restore ke DB kosong | Jumlah user/produk/varian & versi migrasi identik. `migrate status` OK |
| Pemulihan production | Data sebelum backup kembali, data sesudahnya hilang, api sehat |
| Rollback kode (DB lebih baru) | `migrate up` tidak melakukan apa-apa (exit 0), server jalan dengan peringatan |
| `update.sh` dengan migrasi rusak | Backup dibuat, migrasi di-rollback, skrip exit 1, **api lama tetap melayani** (container sama, `/readyz` 200) |
| `up -d --build` langsung dengan migrasi gagal | api dibuat ulang lalu tidak start (inilah alasan memakai `update.sh`) |
| Update tanpa perubahan | ±6 detik, api tidak dibuat ulang |
| `docker stop` api | Graceful shutdown, exit 0 |

## Hasil uji lokal website (2026-12-11)

Saat uji ini image masih dibangun di VPS (`build api web`), jadi baris tentang build dan
"Update dengan build web gagal" menggambarkan alur lama. Hasil lain tetap berlaku.

Stack production lengkap dengan website dijalankan di mesin development dengan nama proyek
terpisah (`sp-livetest`), port 18080/18443, `WEB_DOMAIN=sp.localhost`,
`API_DOMAIN=api.sp.localhost` (sertifikat lokal Caddy), env hasil `.env.prod.example`, dan
tanpa Google. Setelah selesai, semuanya dihapus (`down -v`, image uji dan backup uji
dihapus).

| Cek | Hasil |
|---|---|
| `deploy/update.sh` pertama | Build api + web → migrasi → api sehat → web sehat, ±2 menit di mesin uji. Percobaan pertama berhenti di langkah 2 karena `npm ci` putus koneksi; diulang, berhasil |
| `next build` di dalam image | Tidak memanggil backend: alamat API tidak terjangkau dari build, build tetap sukses. Tidak ada file `.env` yang ikut ke image |
| Port terbuka ke host | Hanya Caddy. web tidak punya port host |
| Halaman lewat Caddy | Beranda (12 produk), halaman produk, `/koleksi`, `/login`, `/daftar`, `sitemap.xml` (106 alamat): 200 lewat HTTP/2 |
| www dan HTTP | `www.` → 301 ke domain utama (path dan query ikut). HTTP → 308 ke HTTPS |
| Masuk lewat website (Chrome headless) | Akun pembeli baru masuk dan sampai di `/akun`. Cookie sesi httpOnly dan Secure, tidak ada token yang bisa dibaca script. Browser memanggil api lewat `API_DOMAIN` (keranjang, pesanan), tidak pernah ke `api:8080` |
| IP pembeli lewat web | Request langsung ke `web:3000` dengan `X-Forwarded-For: 203.0.113.7` tercatat di api sebagai `ip=203.0.113.7`. 10 login gagal dari satu IP → yang ke-11 dijawab 429, IP lain tetap 401 |
| `X-Forwarded-For` palsu lewat Caddy | Diabaikan, di domain website maupun API: tercatat IP LAN asli (atau `172.30.10.1` dari localhost). IP palsu tidak muncul di log api |
| Tombol Google | `GOOGLE_*` kosong: tombol tidak ada dan `/auth/google/status` `false`. Diisi nilai uji lalu `compose.sh up -d`: tombol muncul di `/login` dan `/daftar` tanpa build ulang web |
| Hardening web | User `node`, read-only, `cap_drop ALL`, `no-new-privileges`. Yang bisa ditulis hanya `.next/cache` (volume) dan `/tmp`. Foto diperkecil sharp ke WebP dan disimpan di cache. Tidak ada error tulis, juga setelah staf membersihkan cache katalog |
| Alamat internal | `api:8080` tidak ada di HTML maupun JavaScript yang dikirim ke browser |
| Ukuran & memori | Image web 365 MB, api 117 MB. Saat jalan: web ±120 MB, db ±45 MB, api ±35 MB, caddy ±31 MB, redis ±4 MB |
| `docker stop` web | Berhenti dalam 0,2 detik. Selama mati, website menjawab 502; sehat lagi ±6 detik setelah start |
| Update tanpa perubahan | ±7 detik, tidak ada container yang dibuat ulang. Karena itu `update.sh` hanya membangun `api web`: dengan `build` semua service, image api dibangun dua kali (juga untuk migrate) dan api ikut dibuat ulang setiap update |
| Update dengan build web gagal (`NEXT_PUBLIC_SITE_URL` salah) | Berhenti di langkah 2 dengan nama variabelnya. api dan web lama tetap melayani (container sama, 200) |
| `govulncheck` v1.9.0 di `golang:1.27.5-alpine` | No vulnerabilities found |

## Hasil uji lokal GHCR (2026-12-15)

Alur "VPS hanya menarik image" diuji di mesin development dengan registry sementara
(`registry:2` di `127.0.0.1:55000`) sebagai pengganti GHCR, `IMAGE_REGISTRY=localhost:55000/sp`,
nama proyek terpisah (`sp-ghcrtest`), port 18080/18443. Image api dan web dibangun dari
`Dockerfile` kedua repo, di-push ke registry itu, lalu dihapus dari mesin uji supaya hanya
bisa didapat lewat `pull`. Setelah selesai, semuanya dihapus (`down -v`, registry, image uji).

| Cek | Hasil |
|---|---|
| `deploy/update.sh` pertama | Tarik api + web → migrasi → api sehat → web sehat, ±27 detik. `/readyz` ok, beranda 200, `/admin` tanpa sesi 307, seed katalog jalan dari image yang ditarik |
| Update ke versi api baru (tag SHA baru + `latest`) | ±11 detik. Backup dibuat, hanya api (dan migrate) yang dibuat ulang, web tidak |
| Image lama setelah `latest` pindah (uji terpisah, Docker 29.8 dengan image store containerd seperti instalasi baru) | Image lama jadi `<none>`, lalu `docker image prune -f` menghapusnya dan ruang lapisan miliknya sendiri kembali. Image yang masih punya tag lain (mis. tag SHA sisa rollback) tidak ikut terhapus |
| Rollback `API_TAG=<SHA lama>` | ±11 detik. api kembali ke image versi lama, `/readyz` 200 |
| Tag yang tidak ada | Berhenti di langkah 2 (`not found`), exit 1. Container api tetap yang lama, `/readyz` 200 |
| Skrip job Publish image (bash) | Nama image jadi huruf kecil, tag 7 huruf SHA + `latest`, nilai `NEXT_PUBLIC_*` masuk sebagai build arg dari env, label `org.opencontainers.image.source` terpasang. Variable kosong → berhenti dengan nama variable-nya |

Belum diuji di sini: push sungguhan dari GitHub Actions ke GHCR dan visibilitas paket. Itu
terjadi pada merge pertama ke `master` (bagian 0).
