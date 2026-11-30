package services

import (
	"backend/src/repository"
	"strings"
)

type ShippingRegion struct {
	Province string   `json:"province"`
	Cities   []string `json:"cities,omitempty"`
}

type ShippingOption struct {
	Courier   string           `json:"courier"`
	Name      string           `json:"name"`
	Payment   string           `json:"payment"`
	NeedsResi bool             `json:"needs_resi"`
	Regions   []ShippingRegion `json:"regions,omitempty"`
}

var Provinces = []string{
	"Aceh", "Sumatera Utara", "Sumatera Barat", "Riau", "Kepulauan Riau", "Jambi",
	"Sumatera Selatan", "Kepulauan Bangka Belitung", "Bengkulu", "Lampung",
	"DKI Jakarta", "Jawa Barat", "Banten", "Jawa Tengah", "DI Yogyakarta", "Jawa Timur",
	"Bali", "Nusa Tenggara Barat", "Nusa Tenggara Timur",
	"Kalimantan Barat", "Kalimantan Tengah", "Kalimantan Selatan", "Kalimantan Timur", "Kalimantan Utara",
	"Sulawesi Utara", "Gorontalo", "Sulawesi Tengah", "Sulawesi Barat", "Sulawesi Selatan", "Sulawesi Tenggara",
	"Maluku", "Maluku Utara",
	"Papua", "Papua Barat", "Papua Barat Daya", "Papua Tengah", "Papua Pegunungan", "Papua Selatan",
}

var ShippingOptions = []ShippingOption{
	{
		Courier: "wahana", Name: "Wahana", Payment: repository.ShippingPaymentFree, NeedsResi: true,
		Regions: []ShippingRegion{
			{Province: "DKI Jakarta"},
			{Province: "Jawa Tengah"},
			{Province: "Jawa Timur"},
			{Province: "Jawa Barat", Cities: []string{"bogor", "depok", "bekasi"}},
			{Province: "Banten", Cities: []string{"tangerang"}},
		},
	},
	{Courier: "jnt", Name: "J&T Express", Payment: repository.ShippingPaymentCOD, NeedsResi: true},
	{Courier: "jne", Name: "JNE", Payment: repository.ShippingPaymentCOD, NeedsResi: true},
	{
		Courier: "kurir_toko", Name: "Diantar toko", Payment: repository.ShippingPaymentFree,
		Regions: []ShippingRegion{{Province: "Jawa Barat", Cities: []string{"karawang"}}},
	},
}

type ShippingInfo struct {
	Provinces []string         `json:"provinces"`
	Options   []ShippingOption `json:"options"`
}

func GetShippingInfo() ShippingInfo {
	return ShippingInfo{Provinces: Provinces, Options: ShippingOptions}
}

func CanonicalProvince(name string) (string, bool) {
	name = strings.TrimSpace(name)
	for _, p := range Provinces {
		if strings.EqualFold(p, name) {
			return p, true
		}
	}
	return "", false
}

func FindShippingOption(courier string) (ShippingOption, bool) {
	courier = strings.ToLower(strings.TrimSpace(courier))
	for _, o := range ShippingOptions {
		if o.Courier == courier {
			return o, true
		}
	}
	return ShippingOption{}, false
}

func (o ShippingOption) Serves(province, city string) bool {
	if len(o.Regions) == 0 {
		return true
	}
	city = strings.ToLower(city)
	for _, r := range o.Regions {
		if !strings.EqualFold(r.Province, province) {
			continue
		}
		if len(r.Cities) == 0 {
			return true
		}
		for _, c := range r.Cities {
			if strings.Contains(city, c) {
				return true
			}
		}
	}
	return false
}
