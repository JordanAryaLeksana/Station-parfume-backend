package services

import (
	"backend/src/repository"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestStaffActions(t *testing.T) {
	cases := []struct {
		method, status, role string
		want                 []string
	}{
		{repository.DeliveryCourier, repository.OrderPendingPayment, repository.RoleOwner, []string{ActionCancel}},
		{repository.DeliveryCourier, repository.OrderPendingPayment, repository.RoleWarehouse, []string{}},
		{repository.DeliveryCourier, repository.OrderPaid, repository.RoleOwner, []string{ActionProcess, ActionShip, ActionToPickup, ActionRefund}},
		{repository.DeliveryCourier, repository.OrderPaid, repository.RoleWarehouse, []string{ActionProcess, ActionShip, ActionToPickup}},
		{repository.DeliveryCourier, repository.OrderPaid, repository.RoleCS, []string{}},
		{repository.DeliveryCourier, repository.OrderProcessing, repository.RoleAdmin, []string{ActionShip, ActionToPickup, ActionRefund}},
		{repository.DeliveryCourier, repository.OrderShipped, repository.RoleWarehouse, []string{ActionUpdateShipping, ActionReturn, ActionComplete}},
		{repository.DeliveryCourier, repository.OrderShipped, repository.RoleOwner, []string{ActionUpdateShipping, ActionReturn, ActionComplete, ActionRefund}},
		{repository.DeliveryCourier, repository.OrderReturned, repository.RoleOwner, []string{ActionShip, ActionRefund}},
		{repository.DeliveryCourier, repository.OrderCompleted, repository.RoleOwner, []string{ActionRefund}},
		{repository.DeliveryCourier, repository.OrderCompleted, repository.RoleWarehouse, []string{}},
		{repository.DeliveryPickup, repository.OrderPaid, repository.RoleWarehouse, []string{ActionProcess}},
		{repository.DeliveryPickup, repository.OrderProcessing, repository.RoleWarehouse, []string{ActionComplete}},
		{repository.DeliveryPickup, repository.OrderProcessing, repository.RoleOwner, []string{ActionComplete, ActionRefund}},
		{repository.DeliveryCourier, repository.OrderRefunded, repository.RoleOwner, []string{}},
		{repository.DeliveryCourier, repository.OrderCancelled, repository.RoleOwner, []string{}},
	}
	for _, c := range cases {
		got := StaffActions(&repository.Order{DeliveryMethod: c.method, Status: c.status}, c.role)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s %s = %v, mau %v", c.method, c.status, c.role, got, c.want)
		}
	}
}

func TestRequireAction(t *testing.T) {
	o := &repository.Order{OrderNo: "SPUJI", DeliveryMethod: repository.DeliveryCourier, Status: repository.OrderShipped}
	if err := requireAction(o, repository.RoleWarehouse, ActionReturn); err != nil {
		t.Errorf("gudang boleh menandai paket kembali: %v", err)
	}
	if err := requireAction(o, repository.RoleWarehouse, ActionRefund); err == nil || !isErr(err, ErrForbidden) {
		t.Errorf("gudang tidak boleh refund → forbidden, dapat %v", err)
	}
	if err := requireAction(o, repository.RoleOwner, ActionProcess); err == nil || !isErr(err, ErrConflict) {
		t.Errorf("kemas pesanan yang sudah dikirim → conflict, dapat %v", err)
	}
}

func isErr(err, target error) bool { return errors.Is(err, target) }

func TestResiFor(t *testing.T) {
	jnt, _ := FindShippingOption("jnt")
	toko, _ := FindShippingOption("kurir_toko")
	cases := []struct {
		option ShippingOption
		raw    string
		want   string
		ok     bool
	}{
		{jnt, " jp 1234 5678 90 ", "JP1234567890", true},
		{jnt, "cgk-0012345", "CGK-0012345", true},
		{jnt, "", "", false},
		{jnt, "   ", "", false},
		{jnt, "JP123", "", false},
		{jnt, "JP12345/678", "", false},
		{jnt, strings.Repeat("A", 41), "", false},
		{toko, "", "", true},
		{toko, "antar01", "ANTAR01", true},
	}
	for _, c := range cases {
		got, err := resiFor(c.option, c.raw)
		if (err == nil) != c.ok {
			t.Errorf("%s %q: err %v, mau ok=%v", c.option.Courier, c.raw, err, c.ok)
			continue
		}
		if err != nil && !isErr(err, ErrValidation) {
			t.Errorf("%s %q: mau ErrValidation, dapat %v", c.option.Courier, c.raw, err)
		}
		gotStr := ""
		if got != nil {
			gotStr = *got
		}
		if gotStr != c.want {
			t.Errorf("%s %q = %q, mau %q", c.option.Courier, c.raw, gotStr, c.want)
		}
	}
}
