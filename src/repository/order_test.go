package repository

import (
	"fmt"
	"slices"
	"testing"
)

func TestCanOrderTransition(t *testing.T) {
	statuses := []string{
		OrderPendingPayment, OrderPaid, OrderProcessing, OrderShipped, OrderReturned,
		OrderCompleted, OrderCancelled, OrderExpired, OrderRefunded,
	}
	allowed := map[string][]string{
		DeliveryCourier: {
			"PENDING_PAYMENT→PAID", "PENDING_PAYMENT→CANCELLED", "PENDING_PAYMENT→EXPIRED",
			"PAID→PROCESSING", "PAID→SHIPPED", "PAID→REFUNDED",
			"PROCESSING→SHIPPED", "PROCESSING→REFUNDED",
			"SHIPPED→COMPLETED", "SHIPPED→RETURNED", "SHIPPED→REFUNDED",
			"RETURNED→SHIPPED", "RETURNED→REFUNDED",
			"COMPLETED→REFUNDED",
		},
		DeliveryPickup: {
			"PENDING_PAYMENT→PAID", "PENDING_PAYMENT→CANCELLED", "PENDING_PAYMENT→EXPIRED",
			"PAID→PROCESSING", "PAID→REFUNDED",
			"PROCESSING→COMPLETED", "PROCESSING→REFUNDED",
			"COMPLETED→REFUNDED",
		},
	}
	for method, edges := range allowed {
		for _, from := range statuses {
			for _, to := range statuses {
				want := slices.Contains(edges, fmt.Sprintf("%s→%s", from, to))
				if got := CanOrderTransition(method, from, to); got != want {
					t.Errorf("%s: %s → %s = %v, mau %v", method, from, to, got, want)
				}
			}
		}
	}
	if CanOrderTransition("lainnya", OrderPaid, OrderProcessing) {
		t.Error("cara kirim tidak dikenal tidak boleh punya alur setelah bayar")
	}
	if !CanOrderTransition("lainnya", OrderPendingPayment, OrderPaid) {
		t.Error("pembayaran tetap bisa diterima apa pun cara kirimnya")
	}
}
