package notify

import (
	"backend/src/repository"
	"slices"
	"testing"
)

type recorder struct{ got []string }

func (r *recorder) OrderPaid(repository.Order)           { r.got = append(r.got, "paid") }
func (r *recorder) OrderShipped(repository.Order)        { r.got = append(r.got, "shipped") }
func (r *recorder) OrderReadyForPickup(repository.Order) { r.got = append(r.got, "ready") }
func (r *recorder) OrderReturned(repository.Order)       { r.got = append(r.got, "returned") }

func TestChanged(t *testing.T) {
	t.Cleanup(func() { Use(LogNotifier{}) })
	o := func(method, status string) repository.Order {
		return repository.Order{DeliveryMethod: method, Status: status}
	}
	courier, pickup := repository.DeliveryCourier, repository.DeliveryPickup
	cases := []struct {
		name          string
		before, after repository.Order
		want          []string
	}{
		{"lunas", o(courier, repository.OrderPendingPayment), o(courier, repository.OrderPaid), []string{"paid"}},
		{"dikemas untuk dikirim", o(courier, repository.OrderPaid), o(courier, repository.OrderProcessing), nil},
		{"siap diambil", o(pickup, repository.OrderPaid), o(pickup, repository.OrderProcessing), []string{"ready"}},
		{"ganti ke ambil saat lunas", o(courier, repository.OrderPaid), o(pickup, repository.OrderPaid), nil},
		{"ganti ke ambil saat dikemas", o(courier, repository.OrderProcessing), o(pickup, repository.OrderProcessing), []string{"ready"}},
		{"dikirim", o(courier, repository.OrderProcessing), o(courier, repository.OrderShipped), []string{"shipped"}},
		{"resi dibetulkan", o(courier, repository.OrderShipped), o(courier, repository.OrderShipped), nil},
		{"paket kembali", o(courier, repository.OrderShipped), o(courier, repository.OrderReturned), []string{"returned"}},
		{"kirim ulang", o(courier, repository.OrderReturned), o(courier, repository.OrderShipped), []string{"shipped"}},
		{"selesai", o(courier, repository.OrderShipped), o(courier, repository.OrderCompleted), nil},
		{"dibatalkan", o(courier, repository.OrderPendingPayment), o(courier, repository.OrderCancelled), nil},
	}
	for _, c := range cases {
		rec := &recorder{}
		Use(rec)
		Changed(c.before, c.after)
		if !slices.Equal(rec.got, c.want) {
			t.Errorf("%s: %v, mau %v", c.name, rec.got, c.want)
		}
	}
}
