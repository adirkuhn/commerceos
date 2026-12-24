package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type salesOrderRefundModel struct {
	ID               string     `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string     `gorm:"column:tenant_id;not null;type:uuid"`
	SalesOrderID     string     `gorm:"column:sales_order_id;not null;type:uuid"`
	LineItemID       *string    `gorm:"column:line_item_id;type:uuid"`
	ItemName         string     `gorm:"column:item_name;not null"`
	Quantity         int64      `gorm:"column:quantity;not null"`
	AmountMinorUnits int64      `gorm:"column:amount_minor_units;not null"`
	CurrencyCode     string     `gorm:"column:currency_code;not null"`
	State            string     `gorm:"column:state;not null"`
	Reason           string     `gorm:"column:reason;not null"`
	PaidOn           *time.Time `gorm:"column:paid_on;type:date"`
	Reference        string     `gorm:"column:reference;not null"`
	SourceChangeID   *string    `gorm:"column:source_change_id;type:uuid"`
	InvoiceID        *string    `gorm:"column:invoice_id;type:uuid"`
	CreditNoteID     *string    `gorm:"column:credit_note_id;type:uuid"`
	InvoicePaymentID *string    `gorm:"column:invoice_payment_id;type:uuid"`
	CreatedAt        time.Time  `gorm:"column:created_at;not null;default:now()"`
}

func (salesOrderRefundModel) TableName() string { return "sales_order_refunds" }

func toSalesOrderRefundModel(r omsDomain.SalesOrderRefund) salesOrderRefundModel {
	return salesOrderRefundModel{
		ID: r.ID, TenantID: r.TenantID, SalesOrderID: r.SalesOrderID, LineItemID: r.LineItemID, ItemName: r.ItemName,
		Quantity: r.Quantity, AmountMinorUnits: r.AmountMinorUnits, CurrencyCode: r.CurrencyCode, State: string(r.State),
		Reason: r.Reason, PaidOn: r.PaidOn, Reference: r.Reference, SourceChangeID: r.SourceChangeID,
		InvoiceID: r.InvoiceID, CreditNoteID: r.CreditNoteID, InvoicePaymentID: r.InvoicePaymentID, CreatedAt: r.CreatedAt,
	}
}

func (m salesOrderRefundModel) toDomain() omsDomain.SalesOrderRefund {
	return omsDomain.SalesOrderRefund{
		ID: m.ID, TenantID: m.TenantID, SalesOrderID: m.SalesOrderID, LineItemID: m.LineItemID, ItemName: m.ItemName,
		Quantity: m.Quantity, AmountMinorUnits: m.AmountMinorUnits, CurrencyCode: m.CurrencyCode, State: omsDomain.RefundState(m.State),
		Reason: m.Reason, PaidOn: m.PaidOn, Reference: m.Reference, SourceChangeID: m.SourceChangeID,
		InvoiceID: m.InvoiceID, CreditNoteID: m.CreditNoteID, InvoicePaymentID: m.InvoicePaymentID, CreatedAt: m.CreatedAt,
	}
}

// SalesOrderRefundRepo implements omsDomain.SalesOrderRefundRepository.
type SalesOrderRefundRepo struct{ db *gorm.DB }

var _ omsDomain.SalesOrderRefundRepository = (*SalesOrderRefundRepo)(nil)

func NewSalesOrderRefundRepo(db *gorm.DB) *SalesOrderRefundRepo {
	return &SalesOrderRefundRepo{db: db}
}

func (r *SalesOrderRefundRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("salesOrderRefundRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SalesOrderRefundRepo) Create(ctx context.Context, refund *omsDomain.SalesOrderRefund) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	m := toSalesOrderRefundModel(*refund)
	if m.State == "" {
		m.State = string(omsDomain.RefundStateOpen)
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	// The source change's partial unique index: a replayed change makes
	// no second refund.
	res := tx.Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "tenant_id"}, {Name: "source_change_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "source_change_id IS NOT NULL"}}},
		DoNothing:   true,
	}).Create(&m)
	if res.Error != nil {
		return false, fmt.Errorf("salesOrderRefundRepo.Create: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	*refund = m.toDomain()
	return true, nil
}

func (r *SalesOrderRefundRepo) ListBySalesOrder(ctx context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundModel
	if err := ownTenant(ctx, tx).Where("sales_order_id = ?", salesOrderID).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.ListBySalesOrder: %w", err)
	}
	out := make(omsDomain.SalesOrderRefunds, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (r *SalesOrderRefundRepo) FindByID(ctx context.Context, refundID string) (*omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderRefundModel
	err = ownTenant(ctx, tx).Where("id = ?", refundID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, omsDomain.ErrSalesOrderRefundNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.FindByID: %w", err)
	}
	out := m.toDomain()
	return &out, nil
}

func (r *SalesOrderRefundRepo) FindForUpdate(ctx context.Context, salesOrderID, refundID string) (*omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderRefundModel
	err = ownTenant(ctx, tx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND sales_order_id = ?", refundID, salesOrderID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, omsDomain.ErrSalesOrderRefundNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.FindForUpdate: %w", err)
	}
	out := m.toDomain()
	return &out, nil
}

func (r *SalesOrderRefundRepo) SavePayment(ctx context.Context, refund omsDomain.SalesOrderRefund) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := ownTenant(ctx, tx.Model(&salesOrderRefundModel{})).Where("id = ?", refund.ID).Updates(map[string]any{
		"state": string(refund.State), "paid_on": refund.PaidOn, "reference": refund.Reference,
	})
	if res.Error != nil {
		return fmt.Errorf("salesOrderRefundRepo.SavePayment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrSalesOrderRefundNotFound
	}
	return nil
}

func (r *SalesOrderRefundRepo) OpenMinorUnitsBySalesOrder(ctx context.Context, salesOrderIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		SalesOrderID string
		Open         int64
	}
	if err := ownTenant(ctx, tx.Model(&salesOrderRefundModel{})).
		Select("sales_order_id, SUM(amount_minor_units) AS open").
		Where("state = ? AND sales_order_id IN ?", string(omsDomain.RefundStateOpen), salesOrderIDs).
		Group("sales_order_id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.OpenMinorUnitsBySalesOrder: %w", err)
	}
	for _, row := range rows {
		out[row.SalesOrderID] = row.Open
	}
	return out, nil
}
