//go:build integration

package integration

import (
	"testing"
	"time"
)

func TestSalesStats(t *testing.T) {
	resetData(t)
	owner := ownerToken(t)
	admin := staffToken(t, owner, "admin")
	gudang := staffToken(t, owner, "warehouse")
	cs := staffToken(t, owner, "cs")
	buyer := registerBuyer(t, "penjualan@test.local")
	lav := scalar[uint](t, "select id from variants where code = 'lavender-30-murni'")
	wib := time.FixedZone("WIB", 7*60*60)

	pickup := map[string]any{"delivery_method": "pickup", "recipient_name": "Ambil Sendiri", "recipient_phone": "0812 9999 0000"}
	newOrder := func(qty int, pay bool) (uint, string, int64) {
		t.Helper()
		addToBag(t, buyer, lav, qty)
		id, no := placeOrder(t, buyer, pickup)
		if pay {
			payAndConfirm(t, buyer, id)
		}
		return id, no, scalar[int64](t, "select subtotal from orders where id = ?", id)
	}
	setTime := func(column string, id uint, at time.Time) {
		t.Helper()
		if err := exec(t, "update orders set "+column+" = ? where id = ?", at, id); err != nil {
			t.Fatal(err)
		}
	}

	o1, _, s1 := newOrder(1, true)
	setTime("paid_at", o1, time.Date(2025, 3, 1, 10, 0, 0, 0, wib))
	o2, _, s2 := newOrder(2, true)
	setTime("paid_at", o2, time.Date(2025, 3, 3, 0, 30, 0, 0, wib))
	o3, no3, s3 := newOrder(1, true)
	setTime("paid_at", o3, time.Date(2025, 3, 3, 9, 0, 0, 0, wib))
	refund := s3 - 5000
	if r := call(t, "POST", "/api/v1/admin/orders/"+no3+"/refund", owner, map[string]any{"amount": refund, "note": "dipotong ongkir"}); r.Status != 200 {
		t.Fatalf("dana kembali: %d %s", r.Status, r.Raw)
	}
	setTime("refunded_at", o3, time.Date(2025, 3, 5, 8, 0, 0, 0, wib))
	newOrder(1, false)
	_, _, sToday := newOrder(1, true)

	stats := func(token, query string) resp {
		t.Helper()
		return call(t, "GET", "/api/v1/admin/stats/sales"+query, token, nil)
	}
	figures := func(v any) [4]float64 {
		m, _ := v.(map[string]any)
		return [4]float64{num(m["orders"]), num(m["gross"]), num(m["refunds"]), num(m["net"])}
	}
	f := func(orders int, gross, refunds int64) [4]float64 {
		return [4]float64{float64(orders), float64(gross), float64(refunds), float64(gross - refunds)}
	}

	r := stats(owner, "?from=2025-03-01&to=2025-03-07")
	d := r.Data()
	days := asList(d["days"])
	date := func(i int) any { return days[i].(map[string]any)["date"] }
	check(t, "owner: 7 hari berurutan dari from sampai to", r.Status == 200 && d["from"] == "2025-03-01" && d["to"] == "2025-03-07" &&
		len(days) == 7 && date(0) == "2025-03-01" && date(2) == "2025-03-03" && date(6) == "2025-03-07", r.Status, string(r.Raw))
	if len(days) == 7 {
		check(t, "1 Maret: satu pesanan dibayar", figures(days[0]) == f(1, s1, 0), j(days[0]))
		check(t, "2 Maret kosong: dibayar 00.30 WIB tanggal 3 (masih tanggal 2 di UTC) tidak masuk ke sini", figures(days[1]) == f(0, 0, 0), j(days[1]))
		check(t, "3 Maret: dua pesanan, termasuk yang dibayar 00.30 WIB dan yang kemudian dikembalikan", figures(days[2]) == f(2, s2+s3, 0), j(days[2]))
		check(t, "5 Maret: dana kembali sebagian masuk ke hari dana kembali, bersihnya minus", figures(days[4]) == f(0, 0, refund), j(days[4]))
		check(t, "hari tanpa penjualan berisi nol", figures(days[3]) == f(0, 0, 0) && figures(days[5]) == f(0, 0, 0) && figures(days[6]) == f(0, 0, 0))
	}
	check(t, "total rentang: 3 pesanan, pesanan belum bayar dan pesanan hari ini tidak ikut", figures(d["total"]) == f(3, s1+s2+s3, refund), j(d["total"]))
	check(t, "admin boleh melihat angka yang sama", j(stats(admin, "?from=2025-03-01&to=2025-03-07").Data()) == j(d))

	today := time.Now().In(wib)
	r = stats(admin, "")
	d = r.Data()
	days = asList(d["days"])
	check(t, "tanpa parameter: 30 hari sampai hari ini WIB, hanya pesanan yang dibayar hari ini", r.Status == 200 && len(days) == 30 &&
		d["to"] == today.Format("2006-01-02") && d["from"] == today.AddDate(0, 0, -29).Format("2006-01-02") &&
		figures(days[len(days)-1]) == f(1, sToday, 0) && figures(d["total"]) == f(1, sToday, 0), r.Status, string(r.Raw))
	r = stats(owner, "?to=2025-03-05")
	check(t, "hanya to: 30 hari sampai to", r.Status == 200 && r.Data()["from"] == "2025-02-04" && len(asList(r.Data()["days"])) == 30 &&
		figures(r.Data()["total"]) == f(3, s1+s2+s3, refund), string(r.Raw))
	check(t, "366 hari boleh", stats(owner, "?from=2024-01-01&to=2024-12-31").Status == 200)

	for _, q := range []string{"?from=2025-3-1", "?to=kemarin", "?from=2025-03-08&to=2025-03-01", "?from=2024-01-01&to=2025-01-01"} {
		r := stats(owner, q)
		check(t, "400 untuk "+q, r.Status == 400, r.Status, string(r.Raw))
	}

	check(t, "gudang → 403", stats(gudang, "").Status == 403)
	check(t, "cs → 403", stats(cs, "").Status == 403)
	check(t, "pembeli → 403", stats(buyer, "").Status == 403)
	check(t, "tanpa token → 401", stats("", "").Status == 401)
}
