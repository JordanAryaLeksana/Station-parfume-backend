package services

import (
	"backend/src/config"
	"backend/src/modules/order/models"
	"backend/src/repository"
	"fmt"
	"strings"
	"time"
)

const (
	salesDateLayout  = "2006-01-02"
	salesMaxDays     = 366
	salesDefaultDays = 30
)

var salesZone = time.FixedZone("WIB", 7*60*60)

type salesRow struct {
	Day    string
	N      int64
	Amount int64
}

func SalesStats(query models.SalesStatsQuery) (*models.SalesStats, error) {
	from, to, err := salesRange(query.From, query.To, time.Now())
	if err != nil {
		return nil, err
	}
	end := to.AddDate(0, 0, 1)

	var paid []salesRow
	err = config.DB.Model(&repository.Order{}).
		Select("to_char(paid_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM-DD') AS day, count(*) AS n, coalesce(sum(subtotal), 0) AS amount").
		Where("paid_at >= ? AND paid_at < ?", from, end).
		Group("day").Scan(&paid).Error
	if err != nil {
		return nil, err
	}

	var refunds []salesRow
	err = config.DB.Model(&repository.Order{}).
		Select("to_char(refunded_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM-DD') AS day, count(*) AS n, coalesce(sum(refund_amount), 0) AS amount").
		Where("refunded_at >= ? AND refunded_at < ?", from, end).
		Group("day").Scan(&refunds).Error
	if err != nil {
		return nil, err
	}

	return buildSales(from, to, paid, refunds), nil
}

func salesRange(fromRaw, toRaw string, now time.Time) (time.Time, time.Time, error) {
	today := now.In(salesZone)
	to := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, salesZone)
	if raw := strings.TrimSpace(toRaw); raw != "" {
		day, err := time.ParseInLocation(salesDateLayout, raw, salesZone)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: to harus tanggal YYYY-MM-DD", ErrValidation)
		}
		to = day
	}
	from := to.AddDate(0, 0, 1-salesDefaultDays)
	if raw := strings.TrimSpace(fromRaw); raw != "" {
		day, err := time.ParseInLocation(salesDateLayout, raw, salesZone)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: from harus tanggal YYYY-MM-DD", ErrValidation)
		}
		from = day
	}
	if from.After(to) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: from tidak boleh setelah to", ErrValidation)
	}
	if days := int(to.Sub(from).Hours()/24) + 1; days > salesMaxDays {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: rentang paling panjang %d hari", ErrValidation, salesMaxDays)
	}
	return from, to, nil
}

func buildSales(from, to time.Time, paid, refunds []salesRow) *models.SalesStats {
	out := &models.SalesStats{
		From: from.Format(salesDateLayout),
		To:   to.Format(salesDateLayout),
		Days: []models.SalesDay{},
	}
	index := map[string]int{}
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		date := day.Format(salesDateLayout)
		index[date] = len(out.Days)
		out.Days = append(out.Days, models.SalesDay{Date: date})
	}
	for _, row := range paid {
		if i, ok := index[row.Day]; ok {
			out.Days[i].Orders += row.N
			out.Days[i].Gross += row.Amount
		}
	}
	for _, row := range refunds {
		if i, ok := index[row.Day]; ok {
			out.Days[i].Refunds += row.Amount
		}
	}
	for i := range out.Days {
		day := &out.Days[i]
		day.Net = day.Gross - day.Refunds
		out.Total.Orders += day.Orders
		out.Total.Gross += day.Gross
		out.Total.Refunds += day.Refunds
	}
	out.Total.Net = out.Total.Gross - out.Total.Refunds
	return out
}
