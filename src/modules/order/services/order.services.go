package services

import (
	"backend/src/catalog"
	"backend/src/config"
	cartservices "backend/src/modules/cart/services"
	"backend/src/modules/order/models"
	"backend/src/repository"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var validate = validator.New()

var (
	ErrNotFound   = errors.New("not found")
	ErrValidation = errors.New("validation error")
	ErrForbidden  = errors.New("forbidden")
	ErrConflict   = errors.New("conflict")
)

// PaymentWindow: batas waktu bayar setelah checkout. Lewat dari ini order
// EXPIRED dan stok yang di-reserve dilepas (lihat ExpireOverdueOrders).
const PaymentWindow = 24 * time.Hour

// Checkout membuat order PENDING_PAYMENT dari seluruh isi keranjang user dalam
// satu transaksi: harga & nama disalin (snapshot), stok di-RESERVE (belum
// dipotong; dipotong saat PAID), keranjang dikosongkan.
func Checkout(userID uint, input *models.CheckoutRequestDTO) (*repository.Order, error) {
	input.Normalize()
	if err := validate.Struct(input); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	phone, ok := NormalizePhone(input.RecipientPhone)
	if !ok {
		return nil, fmt.Errorf("%w: nomor WhatsApp penerima tidak valid", ErrValidation)
	}
	now := time.Now()
	expires := now.Add(PaymentWindow)
	order := repository.Order{
		OrderNo:        newOrderNo(),
		UserID:         userID,
		Status:         repository.OrderPendingPayment,
		DeliveryMethod: input.DeliveryMethod,
		RecipientName:  input.RecipientName,
		RecipientPhone: phone,
		BuyerNote:      input.BuyerNote,
		ExpiresAt:      &expires,
	}
	if input.DeliveryMethod == repository.DeliveryCourier {
		province, ok := CanonicalProvince(input.Province)
		if !ok {
			return nil, fmt.Errorf("%w: provinsi %q tidak dikenal", ErrValidation, input.Province)
		}
		option, ok := FindShippingOption(input.Courier)
		if !ok {
			return nil, fmt.Errorf("%w: kurir %q tidak tersedia", ErrValidation, input.Courier)
		}
		if !option.Serves(province, input.City) {
			return nil, fmt.Errorf("%w: %s tidak melayani alamat ini", ErrValidation, option.Name)
		}
		if option.Payment == repository.ShippingPaymentCOD {
			if !input.CodTermsAccepted {
				return nil, fmt.Errorf("%w: setujui dulu ongkir dibayar ke kurir saat paket tiba", ErrValidation)
			}
			order.CodAgreedAt = &now
		}
		courier, payment := option.Courier, option.Payment
		order.Courier, order.ShippingPayment = &courier, &payment
		order.ShippingProvince, order.ShippingCity, order.ShippingDistrict = province, input.City, input.District
		order.ShippingPostal, order.ShippingAddress = input.PostalCode, input.Address
	}
	var orderID uint
	err := config.DB.Transaction(func(tx *gorm.DB) error {
		var cart repository.Cart
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&cart).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("%w: keranjang kosong", ErrValidation)
			}
			return err
		}
		var items []repository.CartItem
		// Urut variant_id: semua checkout mengunci baris stok dengan urutan sama → tidak deadlock.
		if err := cartservices.PreloadCartItem(tx).Where("cart_id = ?", cart.ID).Order("variant_id").Find(&items).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return fmt.Errorf("%w: keranjang kosong", ErrValidation)
		}
		for _, it := range items {
			v := it.Variant
			if !catalog.Purchasable(v) {
				return fmt.Errorf("%w: produk di keranjang (item %d) sudah tidak tersedia", ErrValidation, it.ID)
			}
			// Stok hanya di-reserve untuk produk yang stoknya dihitung (parfum diracik → selalu tersedia).
			if v.Product.TrackStock {
				if err := reserve(tx, v.ID, it.Quantity); err != nil {
					return fmt.Errorf("%w: %s %s", err, v.Product.Name, v.DisplayName())
				}
			}
			item := snapshotItem(v, it.Quantity)
			order.Items = append(order.Items, item)
			order.Subtotal += item.Subtotal
			order.TotalQuantity += it.Quantity
		}
		order.Total = order.Subtotal + order.ShippingFee
		if input.ExpectedTotal != nil && *input.ExpectedTotal != order.Total {
			return fmt.Errorf("%w: total berubah menjadi %d, cek lagi isi tas", ErrConflict, order.Total)
		}

		if err := tx.Create(&order).Error; err != nil {
			return fmt.Errorf("failed to create order: %w", err)
		}
		status := order.Status
		if err := RecordEvent(tx, order.ID, repository.EventCreated, nil, &status, &userID, nil, nil); err != nil {
			return err
		}
		itemIDs := make([]uint, len(items))
		for i, it := range items {
			itemIDs[i] = it.ID
		}
		if err := tx.Where("cart_id = ? AND id IN ?", cart.ID, itemIDs).Delete(&repository.CartItem{}).Error; err != nil {
			return fmt.Errorf("failed to clear cart: %w", err)
		}
		orderID = order.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return GetOrderForUser(orderID, userID)
}

// lockStock mengunci baris varian (SELECT ... FOR UPDATE) dan membaca stoknya.
func lockStock(tx *gorm.DB, variantID uint) (*repository.Variant, error) {
	var v repository.Variant
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "stock", "reserved").First(&v, variantID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &v, err
}

func reserve(tx *gorm.DB, variantID uint, qty int) error {
	v, err := lockStock(tx, variantID)
	if err != nil {
		return err
	}
	if v == nil || v.Available() < qty {
		return fmt.Errorf("%w: stok tidak cukup", ErrValidation)
	}
	return tx.Model(&repository.Variant{}).Where("id = ?", variantID).
		Updates(map[string]any{"reserved": gorm.Expr("reserved + ?", qty), "updated_at": gorm.Expr("now()")}).Error
}

func snapshotItem(v *repository.Variant, qty int) repository.OrderItem {
	variantID, productID := v.ID, v.ProductID
	price, _ := catalog.ListPrice(v) // Purchasable sudah memastikan harga bisa dihitung
	unitPrice := price.Total
	item := repository.OrderItem{
		VariantID:     &variantID,
		ProductID:     &productID,
		ProductName:   v.Product.Name,
		Grade:         v.Product.Grade,
		Concentration: v.Concentration,
		VariantLabel:  v.Label,
		VariantName:   optionalString(v.DisplayName()),
		VariantCode:   v.Code,
		UnitPrice:     unitPrice,
		PricePerML:    price.PerML,
		BottlePrice:   price.BottlePrice,
		Quantity:      qty,
		Subtotal:      unitPrice * int64(qty),
		WeightGram:    v.ShippingWeight(),
		TrackStock:    v.Product.TrackStock,
	}
	if v.Scent != nil {
		item.ScentName = &v.Scent.Name
	}
	if v.Size != nil {
		item.SizeLabel, item.VolumeML = &v.Size.Label, &v.Size.VolumeML
	}
	if len(v.Product.Images) > 0 {
		item.ImageURL = &v.Product.Images[0].URL
	}
	return item
}

// FindOrderForUser mencari pesanan milik user lewat ID angka atau nomor
// pesanan ("SP261111A1B2C3D4", tidak peka huruf besar/kecil). Halaman sukses
// pembayaran (callback_url DOKU) membawa ?order=<nomor pesanan>.
func FindOrderForUser(ref string, userID uint) (*repository.Order, error) {
	return findOrder(config.DB, ref, &userID)
}

func findOrder(db *gorm.DB, ref string, userID *uint) (*repository.Order, error) {
	q := orderQuery(db)
	if userID != nil {
		q = q.Where("user_id = ?", *userID)
	}
	return firstByRef(q, ref)
}

func firstByRef(q *gorm.DB, ref string) (*repository.Order, error) {
	ref = strings.TrimSpace(ref)
	if id, err := strconv.ParseUint(ref, 10, 64); err == nil && id > 0 {
		q = q.Where("id = ?", id)
	} else if ref != "" && len(ref) <= 32 {
		q = q.Where("order_no = ?", strings.ToUpper(ref))
	} else {
		return nil, fmt.Errorf("order %q: %w", ref, ErrNotFound)
	}
	var order repository.Order
	err := q.First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("order %q: %w", ref, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

func GetOrderForUser(orderID, userID uint) (*repository.Order, error) {
	var order repository.Order
	err := orderQuery(config.DB).Where("id = ? AND user_id = ?", orderID, userID).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("order %d: %w", orderID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

func GetOrdersByUser(userID uint) ([]repository.Order, error) {
	var orders []repository.Order
	if err := orderQuery(config.DB).Where("user_id = ?", userID).Order("created_at DESC").Find(&orders).Error; err != nil {
		return nil, fmt.Errorf("failed to get orders: %w", err)
	}
	return orders, nil
}

// CancelOrder: user hanya boleh membatalkan order miliknya yang belum dibayar.
func CancelOrder(orderID, userID uint, reason *string) error {
	return config.DB.Transaction(func(tx *gorm.DB) error {
		order, err := lockOrder(tx, orderID, &userID)
		if err != nil {
			return err
		}
		if order.Status != repository.OrderPendingPayment {
			return fmt.Errorf("%w: order dengan status %s tidak bisa dibatalkan", ErrValidation, order.Status)
		}
		return ApplyStatus(tx, order, repository.OrderCancelled, StatusOpts{ActorID: &userID, Reason: reason})
	})
}

// staffStatusRoles: status yang boleh diset staf lewat PUT /orders/:id/status,
// dan peran yang boleh. PAID & EXPIRED hanya dari sistem (DOKU / job
// kedaluwarsa): menandai lunas manual memotong stok padahal link bayar DOKU
// masih hidup → risiko pembayaran ganda.
var staffStatusRoles = map[string][]string{
	repository.OrderProcessing: {repository.RoleOwner, repository.RoleAdmin, repository.RoleWarehouse},
	repository.OrderShipped:    {repository.RoleOwner, repository.RoleAdmin, repository.RoleWarehouse},
	repository.OrderCompleted:  {repository.RoleOwner, repository.RoleAdmin, repository.RoleWarehouse},
	repository.OrderCancelled:  {repository.RoleOwner, repository.RoleAdmin},
	repository.OrderRefunded:   {repository.RoleOwner, repository.RoleAdmin},
}

// UpdateOrderStatus (staf): pindah status sesuai CanOrderTransition dan peran.
// Mengembalikan status tujuan (huruf besar). Pembatalan oleh staf: pemanggil
// (controller) wajib menutup halaman DOKU Checkout yang masih pending.
func UpdateOrderStatus(orderID uint, role string, input *models.UpdateOrderStatusDTO) (string, error) {
	if err := validate.Struct(input); err != nil {
		return "", fmt.Errorf("%w: %v", ErrValidation, err)
	}
	to := strings.ToUpper(strings.TrimSpace(input.Status))
	if to == repository.OrderPaid || to == repository.OrderExpired {
		return "", fmt.Errorf("%w: status %s hanya diubah otomatis oleh sistem pembayaran", ErrValidation, to)
	}
	roles, ok := staffStatusRoles[to]
	if !ok {
		return "", fmt.Errorf("%w: status %q tidak dikenal", ErrValidation, input.Status)
	}
	if !slices.Contains(roles, role) {
		return "", fmt.Errorf("%w: peran %s tidak boleh mengubah status ke %s", ErrForbidden, role, to)
	}
	return to, config.DB.Transaction(func(tx *gorm.DB) error {
		order, err := lockOrder(tx, orderID, nil)
		if err != nil {
			return err
		}
		return ApplyStatus(tx, order, to, StatusOpts{Reason: input.Reason})
	})
}

type StatusOpts struct {
	ActorID      *uint
	Reason       *string
	Note         *string
	Data         map[string]any
	Extra        map[string]any
	RefundAmount *int64
	Restock      *bool
}

var statusEvents = map[string]string{
	repository.OrderPaid:       repository.EventPaid,
	repository.OrderProcessing: repository.EventProcessed,
	repository.OrderShipped:    repository.EventShipped,
	repository.OrderReturned:   repository.EventReturned,
	repository.OrderCompleted:  repository.EventCompleted,
	repository.OrderCancelled:  repository.EventCancelled,
	repository.OrderExpired:    repository.EventExpired,
	repository.OrderRefunded:   repository.EventRefunded,
}

// ApplyStatus memindahkan status order sesuai alur per cara kirim
// (repository.CanOrderTransition), mengisi timestamp terkait, dan mencatat
// riwayat di order_events. Stok: PAID memotong stok yang di-reserve;
// CANCELLED/EXPIRED dari PENDING_PAYMENT melepas reservasi; REFUNDED
// mengembalikan stok kalau barangnya ada di toko (lihat StatusOpts.Restock).
// Harus dipanggil di dalam transaksi dengan order yang sudah di-lock.
func ApplyStatus(tx *gorm.DB, order *repository.Order, to string, opts StatusOpts) error {
	from := order.Status
	if !repository.CanOrderTransition(order.DeliveryMethod, from, to) {
		return fmt.Errorf("%w: status %s → %s tidak diizinkan", ErrConflict, from, to)
	}
	now := time.Now()
	updates := map[string]any{"status": to}
	for k, v := range opts.Extra {
		updates[k] = v
	}
	data := map[string]any{}
	for k, v := range opts.Data {
		data[k] = v
	}
	switch to {
	case repository.OrderPaid:
		updates["paid_at"] = now
		if err := commitStock(tx, order, true); err != nil {
			return err
		}
	case repository.OrderProcessing:
		updates["processed_at"] = now
	case repository.OrderShipped:
		updates["shipped_at"] = now
		if order.ProcessedAt == nil {
			updates["processed_at"] = now
		}
	case repository.OrderReturned:
		updates["returned_at"] = now
	case repository.OrderCompleted:
		updates["completed_at"] = now
	case repository.OrderRefunded:
		amount := order.Total
		if opts.RefundAmount != nil {
			amount = *opts.RefundAmount
		}
		if amount < 0 || amount > order.Total {
			return fmt.Errorf("%w: dana dikembalikan harus 0 sampai %d", ErrValidation, order.Total)
		}
		restock := from == repository.OrderPaid || from == repository.OrderProcessing || from == repository.OrderReturned
		if opts.Restock != nil {
			restock = *opts.Restock
		}
		if restock {
			if err := returnStock(tx, order, opts.ActorID); err != nil {
				return err
			}
		}
		updates["refunded_at"] = now
		updates["refund_amount"] = amount
		data["refund_amount"], data["restock"] = amount, restock
		// Uang dikembalikan manual lewat dashboard DOKU / transfer; catatan pembayarannya ikut ditandai.
		if err := tx.Model(&repository.Payment{}).Where("order_id = ? AND status = ?", order.ID, repository.PaymentPaid).
			Update("status", repository.PaymentRefunded).Error; err != nil {
			return fmt.Errorf("failed to mark payment refunded: %w", err)
		}
	case repository.OrderCancelled, repository.OrderExpired:
		updates["cancelled_at"] = now
		if opts.Reason != nil {
			updates["cancel_reason"] = *opts.Reason
		}
		if from == repository.OrderPendingPayment {
			if err := releaseStock(tx, order); err != nil {
				return err
			}
		}
	}
	if err := tx.Model(order).Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update order status: %w", err)
	}
	order.Status = to
	note := opts.Note
	if note == nil {
		note = opts.Reason
	}
	return RecordEvent(tx, order.ID, statusEvents[to], &from, &to, opts.ActorID, note, data)
}

func RecordEvent(tx *gorm.DB, orderID uint, action string, from, to *string, actorID *uint, note *string, data map[string]any) error {
	e := repository.OrderEvent{OrderID: orderID, Action: action, StatusFrom: from, StatusTo: to, ActorUserID: actorID, Note: note}
	if len(data) > 0 {
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		e.Data = datatypes.JSON(raw)
	}
	if err := tx.Create(&e).Error; err != nil {
		return fmt.Errorf("failed to record order event: %w", err)
	}
	return nil
}

func returnStock(tx *gorm.DB, order *repository.Order, actorID *uint) error {
	var rows []struct {
		VariantID uint
		Sold      int
	}
	if err := tx.Model(&repository.StockMovement{}).Select("variant_id, -SUM(delta) AS sold").
		Where("order_id = ?", order.ID).Group("variant_id").Having("SUM(delta) < 0").Order("variant_id").
		Scan(&rows).Error; err != nil {
		return err
	}
	oid := order.ID
	for _, r := range rows {
		v, err := lockStock(tx, r.VariantID)
		if err != nil {
			return err
		}
		if v == nil {
			continue
		}
		stock := v.Stock + r.Sold
		if err := tx.Model(&repository.Variant{}).Where("id = ?", v.ID).
			Updates(map[string]any{"stock": stock, "updated_at": gorm.Expr("now()")}).Error; err != nil {
			return err
		}
		m := repository.StockMovement{VariantID: v.ID, Delta: r.Sold, StockAfter: stock, Reason: repository.MovementReturn, OrderID: &oid, UserID: actorID}
		if err := tx.Create(&m).Error; err != nil {
			return err
		}
	}
	return nil
}

func orderItemsWithVariant(tx *gorm.DB, orderID uint) ([]repository.OrderItem, error) {
	var items []repository.OrderItem
	// Hanya item yang stoknya di-reserve saat checkout (snapshot track_stock).
	err := tx.Where("order_id = ? AND variant_id IS NOT NULL AND track_stock", orderID).Order("variant_id").Find(&items).Error
	return items, err
}

// ApplyLatePayment: pembayaran sukses datang untuk order yang sudah EXPIRED/CANCELLED
// (mis. dibayar tepat saat batas waktu habis). Uang sudah diterima, jadi order
// diterima sebagai PAID. Reservasi stoknya sudah dilepas, jadi stok dipotong
// TANPA menyentuh reserved (milik order lain). Hanya dipanggil dari jalur pembayaran
// yang sudah diverifikasi ke DOKU — admin tetap memakai ApplyStatus.
func ApplyLatePayment(tx *gorm.DB, order *repository.Order) error {
	if order.Status != repository.OrderExpired && order.Status != repository.OrderCancelled {
		return fmt.Errorf("%w: pembayaran telat hanya untuk order EXPIRED/CANCELLED (status %s)", ErrValidation, order.Status)
	}
	if err := commitStock(tx, order, false); err != nil {
		return err
	}
	if err := tx.Model(order).Updates(map[string]any{"status": repository.OrderPaid, "paid_at": time.Now()}).Error; err != nil {
		return fmt.Errorf("failed to update order status: %w", err)
	}
	from, to := order.Status, repository.OrderPaid
	order.Status = to
	return RecordEvent(tx, order.ID, repository.EventLatePaid, &from, &to, nil, nil, nil)
}

// commitStock: order dibayar → stok dikurangi (dicatat sebagai "sale"). reserved
// ikut dikurangi kalau stok order ini masih di-reserve (fromReservation).
func commitStock(tx *gorm.DB, order *repository.Order, fromReservation bool) error {
	items, err := orderItemsWithVariant(tx, order.ID)
	if err != nil {
		return err
	}
	for _, it := range items {
		v, err := lockStock(tx, *it.VariantID)
		if err != nil {
			return err
		}
		if v == nil {
			continue
		}
		// Pesanan yang sudah dibayar tetap dipenuhi; kalau admin sudah menurunkan
		// stok di bawah jumlah ini, stok berhenti di 0 (perlu dicek manual).
		stock := max(v.Stock-it.Quantity, 0)
		reserved := v.Reserved
		if fromReservation {
			reserved = max(v.Reserved-it.Quantity, 0)
		}
		if err := tx.Model(&repository.Variant{}).Where("id = ?", v.ID).
			Updates(map[string]any{"stock": stock, "reserved": reserved, "updated_at": gorm.Expr("now()")}).Error; err != nil {
			return err
		}
		if delta := stock - v.Stock; delta != 0 {
			oid := order.ID
			m := repository.StockMovement{VariantID: v.ID, Delta: delta, StockAfter: stock, Reason: repository.MovementSale, OrderID: &oid}
			if err := tx.Create(&m).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// releaseStock: order batal/kedaluwarsa sebelum dibayar → reservasi dilepas.
func releaseStock(tx *gorm.DB, order *repository.Order) error {
	items, err := orderItemsWithVariant(tx, order.ID)
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := tx.Model(&repository.Variant{}).Where("id = ?", *it.VariantID).
			Updates(map[string]any{"reserved": gorm.Expr("GREATEST(reserved - ?, 0)", it.Quantity), "updated_at": gorm.Expr("now()")}).Error; err != nil {
			return fmt.Errorf("failed to release stock: %w", err)
		}
	}
	return nil
}

// OverdueOrderIDs: order PENDING_PAYMENT yang sudah lewat expires_at.
func OverdueOrderIDs(now time.Time) ([]uint, error) {
	var ids []uint
	err := config.DB.Model(&repository.Order{}).
		Where("status = ? AND expires_at < ?", repository.OrderPendingPayment, now).Order("id").Pluck("id", &ids).Error
	return ids, err
}

// ExpireOrder menandai 1 order PENDING_PAYMENT sebagai EXPIRED (reservasi stok
// dilepas). false = order sudah tidak PENDING_PAYMENT (dibayar/dibatalkan duluan).
func ExpireOrder(orderID uint) (bool, error) {
	expired := false
	reason := "batas waktu pembayaran habis"
	err := config.DB.Transaction(func(tx *gorm.DB) error {
		order, err := lockOrder(tx, orderID, nil)
		if err != nil {
			return err
		}
		if order.Status != repository.OrderPendingPayment {
			return nil
		}
		expired = true
		return ApplyStatus(tx, order, repository.OrderExpired, StatusOpts{Reason: &reason})
	})
	return expired, err
}

// ExpireOverdueOrders menandai semua order yang lewat batas bayar sebagai EXPIRED.
// Catatan: modul payment memakai OverdueOrderIDs + ExpireOrder supaya transaksi
// DOKU dicek & ditutup dulu (lihat payment services ReconcileAndExpire).
func ExpireOverdueOrders(now time.Time) (int, error) {
	ids, err := OverdueOrderIDs(now)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		ok, err := ExpireOrder(id)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// LockOrder mengunci baris order (SELECT ... FOR UPDATE). userID nil = tanpa cek pemilik.
func LockOrder(tx *gorm.DB, orderID uint, userID *uint) (*repository.Order, error) {
	return lockOrder(tx, orderID, userID)
}

func lockOrder(tx *gorm.DB, orderID uint, userID *uint) (*repository.Order, error) {
	q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", orderID)
	if userID != nil {
		q = q.Where("user_id = ?", *userID)
	}
	var order repository.Order
	if err := q.First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("order %d: %w", orderID, ErrNotFound)
		}
		return nil, err
	}
	return &order, nil
}

func orderQuery(db *gorm.DB) *gorm.DB {
	return db.Preload("Items", func(db *gorm.DB) *gorm.DB { return db.Order("id") }).
		Preload("Payments", func(db *gorm.DB) *gorm.DB { return db.Order("id") })
}

// newOrderNo: "SP" + yymmdd + 8 karakter acak, mis. SP261106A1B2C3D4.
func newOrderNo() string {
	r := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))[:8]
	return "SP" + time.Now().Format("060102") + r
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
