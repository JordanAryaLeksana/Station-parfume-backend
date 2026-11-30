package models

import "strings"

// CheckoutRequestDTO: order dibuat dari isi keranjang user (harga dari DB, bukan dari klien).
// Alamat disalin ke order sebagai snapshot.
type CheckoutRequestDTO struct {
	DeliveryMethod   string  `json:"delivery_method" validate:"required,oneof=courier pickup"`
	Courier          string  `json:"courier" validate:"required_if=DeliveryMethod courier,max=20"`
	RecipientName    string  `json:"recipient_name" validate:"required,max=255"`
	RecipientPhone   string  `json:"recipient_phone" validate:"required,max=30"`
	Province         string  `json:"province" validate:"required_if=DeliveryMethod courier,max=100"`
	City             string  `json:"city" validate:"required_if=DeliveryMethod courier,max=100"`
	District         string  `json:"district" validate:"required_if=DeliveryMethod courier,max=100"`
	PostalCode       string  `json:"postal_code" validate:"required_if=DeliveryMethod courier,omitempty,len=5,number"`
	Address          string  `json:"address" validate:"required_if=DeliveryMethod courier,max=500"`
	BuyerNote        *string `json:"buyer_note" validate:"omitempty,max=500"`
	CodTermsAccepted bool    `json:"cod_terms_accepted"`
	ExpectedTotal    *int64  `json:"expected_total" validate:"omitempty,gt=0"`
}

func (d *CheckoutRequestDTO) Normalize() {
	for _, s := range []*string{&d.Courier, &d.RecipientName, &d.RecipientPhone, &d.Province, &d.City, &d.District, &d.PostalCode, &d.Address} {
		*s = strings.TrimSpace(*s)
	}
	d.DeliveryMethod = strings.ToLower(strings.TrimSpace(d.DeliveryMethod))
	d.Courier = strings.ToLower(d.Courier)
	if d.BuyerNote != nil {
		note := strings.TrimSpace(*d.BuyerNote)
		d.BuyerNote = &note
		if note == "" {
			d.BuyerNote = nil
		}
	}
}

type CancelOrderDTO struct {
	Reason *string `json:"reason"`
}

// UpdateOrderStatusDTO (admin). Status: PAID, PROCESSING, SHIPPED, COMPLETED, CANCELLED, EXPIRED, REFUNDED.
type UpdateOrderStatusDTO struct {
	Status string  `json:"status" validate:"required"`
	Reason *string `json:"reason"`
}
