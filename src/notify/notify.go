package notify

import (
	"backend/src/repository"
	"log"
	"sync"
)

type Notifier interface {
	OrderPaid(order repository.Order)
	OrderShipped(order repository.Order)
	OrderReadyForPickup(order repository.Order)
	OrderReturned(order repository.Order)
}

type LogNotifier struct{}

func (LogNotifier) OrderPaid(o repository.Order) {
	log.Printf("notifikasi: pesanan %s dibayar", o.OrderNo)
}

func (LogNotifier) OrderShipped(o repository.Order) {
	log.Printf("notifikasi: pesanan %s dikirim", o.OrderNo)
}

func (LogNotifier) OrderReadyForPickup(o repository.Order) {
	log.Printf("notifikasi: pesanan %s siap diambil", o.OrderNo)
}

func (LogNotifier) OrderReturned(o repository.Order) {
	log.Printf("notifikasi: paket pesanan %s kembali ke toko", o.OrderNo)
}

var (
	mu      sync.RWMutex
	current Notifier = LogNotifier{}
)

func Use(n Notifier) {
	mu.Lock()
	defer mu.Unlock()
	current = n
}

func StatusChanged(order repository.Order) {
	mu.RLock()
	n := current
	mu.RUnlock()
	switch order.Status {
	case repository.OrderPaid:
		n.OrderPaid(order)
	case repository.OrderShipped:
		n.OrderShipped(order)
	case repository.OrderProcessing:
		if order.DeliveryMethod == repository.DeliveryPickup {
			n.OrderReadyForPickup(order)
		}
	case repository.OrderReturned:
		n.OrderReturned(order)
	}
}
