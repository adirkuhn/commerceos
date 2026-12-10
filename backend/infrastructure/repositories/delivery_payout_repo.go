package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

type deliveryPayoutModel struct {
	ID                 string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string `gorm:"type:uuid"`
	CourierID          string `gorm:"type:uuid"`
	CourierName        string
	CurrencyCode       string
	PeriodFrom         time.Time `gorm:"type:date"`
	PeriodTo           time.Time `gorm:"type:date"`
	VATRateBasisPoints int       `gorm:"column:vat_rate_basis_points"`
	SubtotalMinor      int64
	VATMinor           int64 `gorm:"column:vat_minor"`
	TotalMinor         int64
	InvoiceReference   string
	Note               string
	Status             string
	PaidAt             time.Time
	VoidedAt           *time.Time
}

func (deliveryPayoutModel) TableName() string { return "delivery_payouts" }

type deliveryPayoutLineModel struct {
	PayoutID       string `gorm:"primaryKey;type:uuid"`
	TenantID       string `gorm:"type:uuid"`
	SalesOrderID   string `gorm:"primaryKey;type:uuid"`
	OrderNumber    string
	ShippingMethod string
	DeliveryDate   time.Time `gorm:"type:date"`
	DistanceMeters *int
	FixedMinor     int64
	PerKmMinor     int64 `gorm:"column:per_km_minor"`
	AmountMinor    int64
	Voided         bool
}

func (deliveryPayoutLineModel) TableName() string { return "delivery_payout_lines" }

// DeliveryPayoutRepo stores courier payouts. The partial unique index on
// delivery_payout_lines keeps an order on one payout that isn't voided.
type DeliveryPayoutRepo struct{ db *gorm.DB }

var _ deliveriesDomain.PayoutRepository = (*DeliveryPayoutRepo)(nil)

func NewDeliveryPayoutRepo(db *gorm.DB) *DeliveryPayoutRepo { return &DeliveryPayoutRepo{db: db} }

func (r *DeliveryPayoutRepo) Create(ctx context.Context, p *deliveriesDomain.Payout) error {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return err
	}
	m := deliveryPayoutModel{
		TenantID: p.TenantID, CourierID: p.CourierID, CourierName: p.CourierName, CurrencyCode: p.CurrencyCode,
		PeriodFrom: p.PeriodFrom, PeriodTo: p.PeriodTo, VATRateBasisPoints: p.VATRateBasisPoints,
		SubtotalMinor: p.Totals.SubtotalMinor, VATMinor: p.Totals.VATMinor, TotalMinor: p.Totals.TotalMinor,
		InvoiceReference: p.InvoiceReference, Note: p.Note, Status: string(p.Status), PaidAt: p.PaidAt, VoidedAt: p.VoidedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("deliveryPayoutRepo.Create: %w", err)
	}
	lines := make([]deliveryPayoutLineModel, 0, len(p.Lines))
	for _, l := range p.Lines {
		lines = append(lines, deliveryPayoutLineModel{
			PayoutID: m.ID, TenantID: p.TenantID, SalesOrderID: l.SalesOrderID, OrderNumber: l.OrderNumber,
			ShippingMethod: l.ShippingMethod, DeliveryDate: l.DeliveryDate, DistanceMeters: l.DistanceMeters,
			FixedMinor: l.Rate.FixedMinor, PerKmMinor: l.Rate.PerKmMinor, AmountMinor: l.AmountMinor,
		})
	}
	if err := tx.Create(&lines).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return deliveriesDomain.ErrPayoutAlreadyPaid
		}
		return fmt.Errorf("deliveryPayoutRepo.Create lines: %w", err)
	}
	p.ID = m.ID
	return nil
}

func (r *DeliveryPayoutRepo) Get(ctx context.Context, id string) (*deliveriesDomain.Payout, error) {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return nil, err
	}
	var m deliveryPayoutModel
	err = tx.Where("id = ?", id).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, deliveriesDomain.ErrPayoutNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("deliveryPayoutRepo.Get: %w", err)
	}
	var lines []deliveryPayoutLineModel
	if err := tx.Where("payout_id = ?", id).Order("delivery_date, order_number").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("deliveryPayoutRepo.Get lines: %w", err)
	}
	p := m.toDomain(lines)
	return &p, nil
}

// List is the courier's payouts, newest first, without their lines.
func (r *DeliveryPayoutRepo) List(ctx context.Context, courierID string) ([]deliveriesDomain.Payout, error) {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return nil, err
	}
	var ms []deliveryPayoutModel
	if err := tx.Where("courier_id = ?", courierID).Order("paid_at DESC, id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deliveryPayoutRepo.List: %w", err)
	}
	out := make([]deliveriesDomain.Payout, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toDomain(nil))
	}
	return out, nil
}

func (r *DeliveryPayoutRepo) Void(ctx context.Context, p *deliveriesDomain.Payout) error {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return err
	}
	res := tx.Model(&deliveryPayoutModel{}).Where("id = ?", p.ID).
		Updates(map[string]any{"status": string(p.Status), "voided_at": p.VoidedAt})
	if res.Error != nil {
		return fmt.Errorf("deliveryPayoutRepo.Void: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return deliveriesDomain.ErrPayoutNotFound
	}
	if err := tx.Model(&deliveryPayoutLineModel{}).Where("payout_id = ?", p.ID).Update("voided", true).Error; err != nil {
		return fmt.Errorf("deliveryPayoutRepo.Void lines: %w", err)
	}
	return nil
}

func (r *DeliveryPayoutRepo) PaidBy(ctx context.Context, salesOrderIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return nil, err
	}
	var lines []deliveryPayoutLineModel
	if err := tx.Where("sales_order_id IN ? AND NOT voided", salesOrderIDs).Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("deliveryPayoutRepo.PaidBy: %w", err)
	}
	for _, l := range lines {
		out[l.SalesOrderID] = l.PayoutID
	}
	return out, nil
}

func (m deliveryPayoutModel) toDomain(lines []deliveryPayoutLineModel) deliveriesDomain.Payout {
	p := deliveriesDomain.Payout{
		ID: m.ID, TenantID: m.TenantID, CourierID: m.CourierID, CourierName: m.CourierName, CurrencyCode: m.CurrencyCode,
		PeriodFrom: calendarDay(m.PeriodFrom), PeriodTo: calendarDay(m.PeriodTo), VATRateBasisPoints: m.VATRateBasisPoints,
		Totals:           deliveriesDomain.Totals{SubtotalMinor: m.SubtotalMinor, VATMinor: m.VATMinor, TotalMinor: m.TotalMinor},
		InvoiceReference: m.InvoiceReference, Note: m.Note, Status: deliveriesDomain.PayoutStatus(m.Status),
		PaidAt: m.PaidAt, VoidedAt: m.VoidedAt,
	}
	for _, l := range lines {
		p.Lines = append(p.Lines, deliveriesDomain.PayoutLine{
			SalesOrderID: l.SalesOrderID, OrderNumber: l.OrderNumber, ShippingMethod: l.ShippingMethod,
			DeliveryDate: calendarDay(l.DeliveryDate), DistanceMeters: l.DistanceMeters,
			Rate: deliveriesDomain.Rate{FixedMinor: l.FixedMinor, PerKmMinor: l.PerKmMinor}, AmountMinor: l.AmountMinor,
		})
	}
	return p
}
