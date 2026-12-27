#!/usr/bin/env bash
# Deploy pertama DAN setiap update versi (setelah CI kedua repo selesai push image
# ke GHCR; git pull repo backend dulu kalau folder deploy/ ikut berubah):
#   deploy/update.sh
# Urutan:
#   1. backup database (kalau db sudah jalan)
#   2. tarik image api dan web sesuai API_TAG / WEB_TAG (migrate memakai image api)
#   3. migrasi database memakai image baru
#   4. baru setelah migrasi sukses, container api diganti versi baru
#   5. setelah api sehat, container web diganti versi baru
#   6. image lama yang tidak terpakai lagi dihapus
# Kalau langkah 1–3 gagal, skrip berhenti dan api serta web yang sedang jalan
# TIDAK disentuh. Jangan update dengan `compose.sh pull` lalu `compose.sh up -d`:
# compose membuat ulang api sebelum menunggu migrasi, jadi migrasi gagal = api mati.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
C="$DIR/compose.sh"

if [ -n "$("$C" ps -q --status running db 2>/dev/null)" ]; then
  echo "==> 1/6 backup database"
  "$DIR/backup.sh"
else
  echo "==> 1/6 backup dilewati (db belum jalan — deploy pertama?)"
fi
echo "==> 2/6 tarik image"
"$C" pull api web
echo "==> 3/6 migrasi database"
"$C" run --rm migrate
echo "==> 4/6 jalankan api versi baru"
"$C" up -d --wait --wait-timeout 180 api
echo "==> 5/6 jalankan web versi baru"
"$C" up -d --remove-orphans --wait --wait-timeout 180
echo "==> 6/6 hapus image lama"
docker image prune -f
"$C" ps
echo "Selesai. Cek: curl -fsS https://<API_DOMAIN>/readyz lalu buka https://<WEB_DOMAIN>"
