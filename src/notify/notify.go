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
	send(moment(order), order)
}

func Changed(before, after repository.Order) {
	if m := moment(after); m != moment(before) {
		send(m, after)
	}
}

func moment(o repository.Order) string {
	switch o.Status {
	case repository.OrderPaid:
		return "paid"
	case repository.OrderShipped:
		return "shipped"
	case repository.OrderProcessing:
		if o.DeliveryMethod == repository.DeliveryPickup {
			return "ready"
		}
	case repository.OrderReturned:
		return "returned"
	}
	return ""
}

func send(m string, order repository.Order) {
	mu.RLock()
	n := current
	mu.RUnlock()
	switch m {
	case "paid":
		n.OrderPaid(order)
	case "shipped":
		n.OrderShipped(order)
	case "ready":
		n.OrderReadyForPickup(order)
	case "returned":
		n.OrderReturned(order)
	}
}
