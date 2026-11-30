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
