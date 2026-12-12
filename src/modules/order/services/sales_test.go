package services

import (
	"backend/src/modules/order/models"
	"errors"
	"testing"
	"time"
)

func TestSalesRange(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, time.UTC)
	day := func(s string) time.Time {
		d, err := time.ParseInLocation(salesDateLayout, s, salesZone)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	cases := []struct {
		name, from, to   string
		wantFrom, wantTo string
		wantErr          bool
	}{
		{"default: 30 hari sampai hari ini WIB", "", "", "2026-11-13", "2026-12-12", false},
		{"hanya to", "", "2026-03-31", "2026-03-02", "2026-03-31", false},
		{"hanya from", "2026-12-01", "", "2026-12-01", "2026-12-12", false},
		{"satu hari", "2026-02-28", "2026-02-28", "2026-02-28", "2026-02-28", false},
		{"366 hari boleh", "2024-01-01", "2024-12-31", "2024-01-01", "2024-12-31", false},
		{"spasi diabaikan", " 2026-12-01 ", " 2026-12-05 ", "2026-12-01", "2026-12-05", false},
		{"367 hari ditolak", "2024-01-01", "2025-01-01", "", "", true},
		{"from setelah to", "2026-12-05", "2026-12-01", "", "", true},
		{"from setelah hari ini tanpa to", "2026-12-13", "", "", "", true},
		{"format salah", "2026-3-1", "", "", "", true},
		{"tanggal tidak ada", "", "2026-02-30", "", "", true},
		{"bukan tanggal", "kemarin", "", "", "", true},
	}
	for _, c := range cases {
		from, to, err := salesRange(c.from, c.to, now)
		if c.wantErr {
			if !errors.Is(err, ErrValidation) {
				t.Errorf("%s: err = %v, mau ErrValidation", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: err = %v", c.name, err)
			continue
		}
		if !from.Equal(day(c.wantFrom)) || !to.Equal(day(c.wantTo)) {
			t.Errorf("%s: %s..%s, mau %s..%s", c.name, from.Format(salesDateLayout), to.Format(salesDateLayout), c.wantFrom, c.wantTo)
		}
	}
}

func TestBuildSales(t *testing.T) {
	from := time.Date(2026, 2, 27, 0, 0, 0, 0, salesZone)
	to := time.Date(2026, 3, 2, 0, 0, 0, 0, salesZone)
	got := buildSales(from, to,
		[]salesRow{{Day: "2026-02-27", N: 2, Amount: 120000}, {Day: "2026-03-01", N: 1, Amount: 50000}, {Day: "2026-03-09", N: 4, Amount: 999}},
		[]salesRow{{Day: "2026-03-01", N: 1, Amount: 20000}, {Day: "2026-03-02", N: 1, Amount: 70000}},
	)
	want := []models.SalesDay{
		{Date: "2026-02-27", SalesFigures: models.SalesFigures{Orders: 2, Gross: 120000, Net: 120000}},
		{Date: "2026-02-28"},
		{Date: "2026-03-01", SalesFigures: models.SalesFigures{Orders: 1, Gross: 50000, Refunds: 20000, Net: 30000}},
		{Date: "2026-03-02", SalesFigures: models.SalesFigures{Refunds: 70000, Net: -70000}},
	}
	if got.From != "2026-02-27" || got.To != "2026-03-02" || len(got.Days) != len(want) {
		t.Fatalf("rentang %s..%s dengan %d hari, mau 2026-02-27..2026-03-02 dengan %d hari", got.From, got.To, len(got.Days), len(want))
	}
	for i := range want {
		if got.Days[i] != want[i] {
			t.Errorf("hari %d = %+v, mau %+v", i, got.Days[i], want[i])
		}
	}
	wantTotal := models.SalesFigures{Orders: 3, Gross: 170000, Refunds: 90000, Net: 80000}
	if got.Total != wantTotal {
		t.Errorf("total = %+v, mau %+v", got.Total, wantTotal)
	}
}

func TestBuildSalesEmpty(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, salesZone)
	got := buildSales(day, day, nil, nil)
	if len(got.Days) != 1 || got.Days[0] != (models.SalesDay{Date: "2026-12-12"}) || got.Total != (models.SalesFigures{}) {
		t.Errorf("tanpa data = %+v", got)
	}
}
