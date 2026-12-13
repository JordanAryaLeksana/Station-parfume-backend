package models

import (
	"backend/src/repository"
	"time"
)

type AdminOrderQuery struct {
	Status string `form:"status"`
	Q      string `form:"q"`
	Limit  int    `form:"limit"`
	Offset int    `form:"offset"`
}

type AdminBuyer struct {
	ID    uint    `json:"id"`
	Name  string  `json:"name"`
	Email string  `json:"email"`
	Phone *string `json:"phone,omitempty"`
}

type AdminPayment struct {
	ID             uint       `json:"id"`
	ReferenceID    string     `json:"reference_id"`
	Status         string     `json:"status"`
	Amount         int64      `json:"amount"`
	PaymentMethod  *string    `json:"payment_method,omitempty"`
	PaymentChannel *string    `json:"payment_channel,omitempty"`
	FailureReason  *string    `json:"failure_reason,omitempty"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type AdminOrder struct {
	repository.Order
	Buyer    AdminBuyer              `json:"buyer"`
	Payments []AdminPayment          `json:"payments,omitempty"`
	Events   []repository.OrderEvent `json:"events,omitempty"`
	Actions  []string                `json:"actions"`
}

type AdminOrderPage struct {
	Orders []AdminOrder `json:"orders"`
	Total  int64        `json:"total"`
}

type StaffNoteDTO struct {
	Note *string `json:"note" validate:"omitempty,max=500"`
}

type ShipOrderDTO struct {
	Courier         string  `json:"courier" validate:"required,max=20"`
	TrackingNumber  string  `json:"tracking_number" validate:"max=60"`
	ShippingPayment *string `json:"shipping_payment" validate:"omitempty,oneof=cod free paid"`
	Note            *string `json:"note" validate:"omitempty,max=500"`
}

type UpdateShippingDTO struct {
	Courier        string  `json:"courier" validate:"required,max=20"`
	TrackingNumber string  `json:"tracking_number" validate:"max=60"`
	Note           *string `json:"note" validate:"omitempty,max=500"`
}

type StaffCancelDTO struct {
	Reason string `json:"reason" validate:"required,max=500"`
}

type RefundOrderDTO struct {
	Amount  *int64 `json:"amount" validate:"required,min=0"`
	Note    string `json:"note" validate:"required,max=500"`
	Restock *bool  `json:"restock"`
}

type ChangeDeliveryDTO struct {
	DeliveryMethod string  `json:"delivery_method" validate:"required,oneof=pickup"`
	Note           *string `json:"note" validate:"omitempty,max=500"`
}

type SalesStatsQuery struct {
	From string `form:"from"`
	To   string `form:"to"`
}

type SalesFigures struct {
	Orders  int64 `json:"orders"`
	Gross   int64 `json:"gross"`
	Refunds int64 `json:"refunds"`
	Net     int64 `json:"net"`
}

type SalesDay struct {
	Date string `json:"date"`
	SalesFigures
}

type SalesStats struct {
	From  string       `json:"from"`
	To    string       `json:"to"`
	Days  []SalesDay   `json:"days"`
	Total SalesFigures `json:"total"`
}
