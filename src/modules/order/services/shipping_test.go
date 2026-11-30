package services

import "testing"

func TestProvinces(t *testing.T) {
	if len(Provinces) != 38 {
		t.Fatalf("jumlah provinsi %d, mau 38", len(Provinces))
	}
	seen := map[string]bool{}
	for _, p := range Provinces {
		if seen[p] {
			t.Errorf("provinsi dobel: %s", p)
		}
		seen[p] = true
	}
	if p, ok := CanonicalProvince("  dki jakarta "); !ok || p != "DKI Jakarta" {
		t.Errorf("CanonicalProvince = %q %v", p, ok)
	}
	if _, ok := CanonicalProvince("Jakarta Raya"); ok {
		t.Error("nama provinsi asing harus ditolak")
	}
}

func TestShippingOptionServes(t *testing.T) {
	cases := []struct {
		courier, province, city string
		want                    bool
	}{
		{"wahana", "DKI Jakarta", "Jakarta Selatan", true},
		{"wahana", "Jawa Tengah", "Semarang", true},
		{"wahana", "Jawa Timur", "Surabaya", true},
		{"wahana", "Jawa Barat", "Kota Bekasi", true},
		{"wahana", "Jawa Barat", "Kab. Bogor", true},
		{"wahana", "Jawa Barat", "Depok", true},
		{"wahana", "Banten", "Tangerang Selatan", true},
		{"wahana", "Jawa Barat", "Bandung", false},
		{"wahana", "Jawa Barat", "Karawang", false},
		{"wahana", "Banten", "Serang", false},
		{"wahana", "DI Yogyakarta", "Sleman", false},
		{"wahana", "Bali", "Denpasar", false},
		{"jnt", "Papua", "Jayapura", true},
		{"jne", "Jawa Barat", "Bandung", true},
		{"kurir_toko", "Jawa Barat", "Kabupaten Karawang", true},
		{"kurir_toko", "Jawa Barat", "Bekasi", false},
		{"kurir_toko", "Banten", "Karawang", false},
	}
	for _, c := range cases {
		o, ok := FindShippingOption(c.courier)
		if !ok {
			t.Fatalf("kurir %s tidak ada", c.courier)
		}
		if got := o.Serves(c.province, c.city); got != c.want {
			t.Errorf("%s ke %s/%s = %v, mau %v", c.courier, c.province, c.city, got, c.want)
		}
	}
	if _, ok := FindShippingOption("sicepat"); ok {
		t.Error("kurir yang tidak dipakai toko harus ditolak")
	}
	if o, _ := FindShippingOption(" JNT "); o.Payment != "cod" {
		t.Error("J&T: ongkir COD")
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"081234567890", "081234567890", true},
		{"+62 812-3456-7890", "081234567890", true},
		{"62812 3456 7890", "081234567890", true},
		{"812.3456.7890", "081234567890", true},
		{"(0812) 3456 789", "08123456789", true},
		{"0212345678", "0212345678", false},
		{"0812", "0812", false},
		{"08123456789012345", "08123456789012345", false},
		{"bukan nomor", "bukannomor", false},
	}
	for _, c := range cases {
		got, ok := NormalizePhone(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("NormalizePhone(%q) = %q %v, mau %q %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
