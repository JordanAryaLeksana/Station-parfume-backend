//go:build integration

package integration

import (
	"context"
	"testing"

	"backend/migrations"
	"backend/src/config"
)

func exec(t *testing.T, q string, args ...any) error {
	t.Helper()
	return config.DB.Exec(q, args...).Error
}

func TestMigration00005DownUp(t *testing.T) {
	resetData(t)
	ctx := context.Background()
	sqlDB, err := config.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	p, err := migrations.NewProvider(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	uid := scalar[uint](t, "select id from users order by id limit 1")
	insert := `insert into orders (order_no, user_id, status, subtotal, shipping_fee, total, total_quantity,
		delivery_method, courier, shipping_payment, tracking_number,
		recipient_name, recipient_phone, shipping_province, shipping_city, shipping_district, shipping_postal, shipping_address,
		paid_at, shipped_at, returned_at)
		values (?, ?, 'RETURNED', 50000, 0, 50000, 1, ?, ?, ?, ?, 'Uji', '081234567890', ?, 'Bekasi', 'Bekasi Timur', ?, ?, now(), now(), now())`
	if err := exec(t, insert, "SPUJIRETUR01", uid, "courier", "jnt", "cod", "JT123456", "Jawa Barat", "17111", "Jl. Uji 1"); err != nil {
		t.Fatal(err)
	}
	check(t, "pickup tidak boleh punya kurir", exec(t, insert, "SPUJIPICK01", uid, "pickup", "jnt", nil, nil, "", "", "") != nil)
	check(t, "kirim tanpa alamat ditolak", exec(t, insert, "SPUJIKOSONG1", uid, "courier", "jnt", "cod", nil, "Jawa Barat", "17111", "") != nil)
	check(t, "cara kirim tidak dikenal ditolak", exec(t, insert, "SPUJIASING01", uid, "kapal", nil, nil, nil, "Jawa Barat", "17111", "Jl. Uji 2") != nil)
	check(t, "REFUNDED tanpa jumlah dana ditolak",
		exec(t, "update orders set status = 'REFUNDED' where order_no = 'SPUJIRETUR01'") != nil)
	check(t, "dana kembali lebih dari total ditolak",
		exec(t, "update orders set status = 'REFUNDED', refunded_at = now(), refund_amount = 60000 where order_no = 'SPUJIRETUR01'") != nil)

	cols := func() int {
		return scalar[int](t, `select count(*) from information_schema.columns where table_name = 'orders' and column_name in
			('delivery_method', 'courier', 'shipping_payment', 'cod_agreed_at', 'tracking_number',
			 'processed_at', 'returned_at', 'refunded_at', 'refund_amount')`)
	}
	events := func() int {
		return scalar[int](t, "select count(*) from information_schema.tables where table_name = 'order_events'")
	}
	check(t, "00005 terpasang: 9 kolom + tabel order_events", cols() == 9 && events() == 1)
	if _, err := p.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	check(t, "down: kolom & tabel hilang, RETURNED jadi SHIPPED", cols() == 0 && events() == 0 &&
		scalar[string](t, "select status from orders where order_no = 'SPUJIRETUR01'") == "SHIPPED")
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check(t, "up lagi: baris lama jadi kirim + ongkir gratis", cols() == 9 && events() == 1 &&
		scalar[string](t, "select delivery_method || '/' || shipping_payment from orders where order_no = 'SPUJIRETUR01'") == "courier/free")
	resetData(t)
}
