package services

import (
	"backend/src/config"
	"backend/src/modules/order/models"
	"backend/src/repository"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
)

const (
	ActionProcess        = "process"
	ActionShip           = "ship"
	ActionUpdateShipping = "update_shipping"
	ActionReturn         = "return"
	ActionComplete       = "complete"
	ActionCancel         = "cancel"
	ActionRefund         = "refund"
	ActionToPickup       = "to_pickup"
)

var (
	fulfilmentRoles = []string{repository.RoleOwner, repository.RoleAdmin, repository.RoleWarehouse}
	moneyRoles      = []string{repository.RoleOwner, repository.RoleAdmin}
)

var allStatuses = []string{
	repository.OrderPendingPayment, repository.OrderPaid, repository.OrderProcessing, repository.OrderShipped,
	repository.OrderReturned, repository.OrderCompleted, repository.OrderCancelled, repository.OrderExpired, repository.OrderRefunded,
}

func StaffActions(order *repository.Order, role string) []string {
	actions := []string{}
	can := func(to string) bool { return repository.CanOrderTransition(order.DeliveryMethod, order.Status, to) }
	courier := order.DeliveryMethod == repository.DeliveryCourier
	if slices.Contains(fulfilmentRoles, role) {
		if order.Status == repository.OrderPaid && can(repository.OrderProcessing) {
			actions = append(actions, ActionProcess)
		}
		if courier && can(repository.OrderShipped) {
			actions = append(actions, ActionShip)
		}
		if courier && order.Status == repository.OrderShipped {
			actions = append(actions, ActionUpdateShipping)
		}
		if can(repository.OrderReturned) {
			actions = append(actions, ActionReturn)
		}
		if can(repository.OrderCompleted) {
			actions = append(actions, ActionComplete)
		}
		if courier && (order.Status == repository.OrderPaid || order.Status == repository.OrderProcessing) {
			actions = append(actions, ActionToPickup)
		}
	}
	if slices.Contains(moneyRoles, role) {
		if order.Status == repository.OrderPendingPayment {
			actions = append(actions, ActionCancel)
		}
		if can(repository.OrderRefunded) {
			actions = append(actions, ActionRefund)
		}
	}
	return actions
}

func requireAction(order *repository.Order, role, action string) error {
	if slices.Contains(StaffActions(order, role), action) {
		return nil
	}
	for _, r := range repository.StaffRoles {
		if slices.Contains(StaffActions(order, r), action) {
			return fmt.Errorf("%w: peran %s tidak boleh melakukan %s", ErrForbidden, role, action)
		}
	}
	return fmt.Errorf("%w: %s tidak berlaku untuk pesanan %s (%s)", ErrConflict, action, order.OrderNo, order.Status)
}

func parseStatuses(raw string) ([]string, error) {
	var out []string
	for _, s := range strings.Split(raw, ",") {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if !slices.Contains(allStatuses, s) {
			return nil, fmt.Errorf("%w: status %q tidak dikenal", ErrValidation, s)
		}
		out = append(out, s)
	}
	return out, nil
}

func ListAdminOrders(query models.AdminOrderQuery) (*models.AdminOrderPage, error) {
	statuses, err := parseStatuses(query.Status)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := max(query.Offset, 0)
	q := config.DB.Model(&repository.Order{}).Joins("JOIN users ON users.id = orders.user_id")
	if len(statuses) > 0 {
		q = q.Where("orders.status IN ?", statuses)
	}
	if term := strings.TrimSpace(query.Q); term != "" {
		like := "%" + strings.ToLower(term) + "%"
		cond := config.DB.Where("lower(orders.order_no) LIKE ?", like).
			Or("lower(orders.recipient_name) LIKE ?", like).
			Or("lower(orders.tracking_number) LIKE ?", like).
			Or("lower(users.email) LIKE ?", like).
			Or("lower(users.name) LIKE ?", like)
		if phone, ok := NormalizePhone(term); ok {
			cond = cond.Or("orders.recipient_phone = ?", phone)
		}
		q = q.Where(cond)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	order := "orders.created_at DESC, orders.id DESC"
	if len(statuses) > 0 && !slices.ContainsFunc(statuses, func(s string) bool {
		return s != repository.OrderPaid && s != repository.OrderProcessing
	}) {
		order = "orders.paid_at ASC, orders.id ASC"
	}
	var orders []repository.Order
	err = q.Select("orders.*").Preload("Items", func(db *gorm.DB) *gorm.DB { return db.Order("id") }).
		Order(order).Limit(limit).Offset(offset).Find(&orders).Error
	if err != nil {
		return nil, err
	}
	buyers, err := loadBuyers(orders)
	if err != nil {
		return nil, err
	}
	page := &models.AdminOrderPage{Orders: make([]models.AdminOrder, len(orders)), Total: total}
	for i, o := range orders {
		page.Orders[i] = models.AdminOrder{Order: o, Buyer: buyers[o.UserID], Actions: []string{}}
	}
	return page, nil
}

func CountOrdersByStatus() (map[string]int64, error) {
	counts := map[string]int64{}
	for _, s := range allStatuses {
		counts[s] = 0
	}
	var rows []struct {
		Status string
		N      int64
	}
	if err := config.DB.Model(&repository.Order{}).Select("status, count(*) AS n").Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		counts[r.Status] = r.N
	}
	return counts, nil
}

func FindAdminOrder(ref, role string) (*models.AdminOrder, error) {
	order, err := findOrder(config.DB, ref, nil)
	if err != nil {
		return nil, err
	}
	return adminView(config.DB, order, role)
}

func adminView(db *gorm.DB, order *repository.Order, role string) (*models.AdminOrder, error) {
	buyers, err := loadBuyers([]repository.Order{*order})
	if err != nil {
		return nil, err
	}
	var events []repository.OrderEvent
	if err := db.Where("order_id = ?", order.ID).Order("id").Find(&events).Error; err != nil {
		return nil, err
	}
	var payments []repository.Payment
	if err := db.Where("order_id = ?", order.ID).Order("id").Find(&payments).Error; err != nil {
		return nil, err
	}
	view := &models.AdminOrder{Order: *order, Buyer: buyers[order.UserID], Events: events, Actions: StaffActions(order, role)}
	view.Order.Payments = nil
	for _, p := range payments {
		view.Payments = append(view.Payments, models.AdminPayment{
			ID: p.ID, ReferenceID: p.ReferenceID, Status: p.Status, Amount: p.Amount,
			PaymentMethod: p.PaymentMethod, PaymentChannel: p.PaymentChannel, FailureReason: p.FailureReason,
			PaidAt: p.PaidAt, CreatedAt: p.CreatedAt,
		})
	}
	return view, nil
}

func loadBuyers(orders []repository.Order) (map[uint]models.AdminBuyer, error) {
	ids := make([]uint, 0, len(orders))
	for _, o := range orders {
		ids = append(ids, o.UserID)
	}
	out := map[uint]models.AdminBuyer{}
	if len(ids) == 0 {
		return out, nil
	}
	var users []repository.User
	if err := config.DB.Unscoped().Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, u := range users {
		out[u.ID] = models.AdminBuyer{ID: u.ID, Name: u.Name, Email: u.Email, Phone: u.Phone}
	}
	return out, nil
}
