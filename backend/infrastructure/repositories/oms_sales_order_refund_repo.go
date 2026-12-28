package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type salesOrderRefundModel struct {
	ID                 string     `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string     `gorm:"column:tenant_id;not null;type:uuid"`
	SalesOrderID       string     `gorm:"column:sales_order_id;not null;type:uuid"`
	LineItemID         *string    `gorm:"column:line_item_id;type:uuid"`
	ItemName           string     `gorm:"column:item_name;not null"`
	Quantity           int64      `gorm:"column:quantity;not null"`
	AmountMinorUnits   int64      `gorm:"column:amount_minor_units;not null"`
	GoodsMinorUnits    *int64     `gorm:"column:goods_minor_units"`
	CurrencyCode       string     `gorm:"column:currency_code;not null"`
	State              string     `gorm:"column:state;not null"`
	Reason             string     `gorm:"column:reason;not null"`
	PaidOn             *time.Time `gorm:"column:paid_on;type:date"`
	Reference          string     `gorm:"column:reference;not null"`
	SourceChangeID     *string    `gorm:"column:source_change_id;type:uuid"`
	InvoiceID          *string    `gorm:"column:invoice_id;type:uuid"`
	CreditNoteID       *string    `gorm:"column:credit_note_id;type:uuid"`
	InvoicePaymentID   *string    `gorm:"column:invoice_payment_id;type:uuid"`
	AfterInvoiceIssued bool       `gorm:"column:after_invoice_issued;not null;default:false"`
	CreatedAt          time.Time  `gorm:"column:created_at;not null;default:now()"`

	Route                   string     `gorm:"column:route;not null"`
	DispatchState           string     `gorm:"column:dispatch_state;not null"`
	Attempts                int        `gorm:"column:attempts;not null"`
	Retries                 int        `gorm:"column:retries;not null"`
	LastError               string     `gorm:"column:last_error;not null"`
	LastAttemptAt           *time.Time `gorm:"column:last_attempt_at"`
	LastCheckedAt           *time.Time `gorm:"column:last_checked_at"`
	CheckOutcome            string     `gorm:"column:check_outcome;not null"`
	ChannelRefundReference  string     `gorm:"column:channel_refund_reference;not null"`
	ChannelAmountMinorUnits *int64     `gorm:"column:channel_amount_minor_units"`
	IgnoredChannelRefunds   textArray  `gorm:"column:ignored_channel_refunds;type:text[];not null"`
	ClaimToken              string     `gorm:"column:claim_token;not null"`
	ClaimedUntil            *time.Time `gorm:"column:claimed_until"`
	NotBefore               *time.Time `gorm:"column:not_before"`
	DispatchNote            string     `gorm:"column:dispatch_note;not null"`
	SendMode                *string    `gorm:"column:send_mode"`
	RecheckDueAt            *time.Time `gorm:"column:recheck_due_at"`
	RecheckedAt             *time.Time `gorm:"column:rechecked_at"`
}

func (salesOrderRefundModel) TableName() string { return "sales_order_refunds" }

func toSalesOrderRefundModel(r omsDomain.SalesOrderRefund) salesOrderRefundModel {
	return salesOrderRefundModel{
		ID: r.ID, TenantID: r.TenantID, SalesOrderID: r.SalesOrderID, LineItemID: r.LineItemID, ItemName: r.ItemName,
		Quantity: r.Quantity, AmountMinorUnits: r.AmountMinorUnits, GoodsMinorUnits: goodsColumn(r), CurrencyCode: r.CurrencyCode, State: string(r.State),
		Reason: r.Reason, PaidOn: r.PaidOn, Reference: r.Reference, SourceChangeID: r.SourceChangeID,
		InvoiceID: r.InvoiceID, CreditNoteID: r.CreditNoteID, InvoicePaymentID: r.InvoicePaymentID,
		AfterInvoiceIssued: r.AfterInvoiceIssued, CreatedAt: r.CreatedAt,
		Route: r.Route, DispatchState: string(r.DispatchState), Attempts: r.Attempts, Retries: r.Retries,
		LastError: r.LastError, LastAttemptAt: r.LastAttemptAt, LastCheckedAt: r.LastCheckedAt, CheckOutcome: string(r.CheckOutcome),
		ChannelRefundReference: r.ChannelRefundReference, ChannelAmountMinorUnits: r.ChannelAmountMinorUnits,
		IgnoredChannelRefunds: textArray(append([]string{}, r.IgnoredChannelRefunds...)), ClaimToken: r.ClaimToken,
		ClaimedUntil: r.ClaimedUntil, NotBefore: r.NotBefore, DispatchNote: r.DispatchNote, SendMode: sendModeColumn(r.SendMode),
		RecheckDueAt: r.RecheckDueAt, RecheckedAt: r.RecheckedAt,
	}
}

func (m salesOrderRefundModel) toDomain() omsDomain.SalesOrderRefund {
	return omsDomain.SalesOrderRefund{
		ID: m.ID, TenantID: m.TenantID, SalesOrderID: m.SalesOrderID, LineItemID: m.LineItemID, ItemName: m.ItemName,
		Quantity: m.Quantity, AmountMinorUnits: m.AmountMinorUnits, GoodsMinorUnits: derefInt64(m.GoodsMinorUnits), CurrencyCode: m.CurrencyCode, State: omsDomain.RefundState(m.State),
		Reason: m.Reason, PaidOn: m.PaidOn, Reference: m.Reference, SourceChangeID: m.SourceChangeID,
		InvoiceID: m.InvoiceID, CreditNoteID: m.CreditNoteID, InvoicePaymentID: m.InvoicePaymentID,
		AfterInvoiceIssued: m.AfterInvoiceIssued, CreatedAt: m.CreatedAt,
		Route: m.Route, DispatchState: omsDomain.DispatchState(m.DispatchState), Attempts: m.Attempts, Retries: m.Retries,
		LastError: m.LastError, LastAttemptAt: m.LastAttemptAt, LastCheckedAt: m.LastCheckedAt, CheckOutcome: omsDomain.CheckOutcome(m.CheckOutcome),
		ChannelRefundReference: m.ChannelRefundReference, ChannelAmountMinorUnits: m.ChannelAmountMinorUnits,
		IgnoredChannelRefunds: []string(m.IgnoredChannelRefunds), ClaimToken: m.ClaimToken,
		ClaimedUntil: m.ClaimedUntil, NotBefore: m.NotBefore, DispatchNote: m.DispatchNote,
		SendMode:     omsDomain.RefundSendMode(derefString(m.SendMode)),
		RecheckDueAt: m.RecheckDueAt, RecheckedAt: m.RecheckedAt,
	}
}

// sendModeColumn is staff's send mode, NULL when they did not choose.
func sendModeColumn(m omsDomain.RefundSendMode) *string {
	if m == "" {
		return nil
	}
	s := string(m)
	return &s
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
	if m.DispatchState == "" {
		// Recorded without a route decision: never sent by itself.
		m.DispatchState, m.CheckOutcome = string(omsDomain.DispatchCheckByHand), string(omsDomain.CheckNeverSent)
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
		"dispatch_state": string(refund.DispatchState), "check_outcome": string(refund.CheckOutcome),
		"claim_token": refund.ClaimToken, "claimed_until": refund.ClaimedUntil, "not_before": refund.NotBefore,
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

var _ omsDomain.SalesOrderRefundLinks = (*SalesOrderRefundRepo)(nil)

func (r *SalesOrderRefundRepo) LinkInvoice(ctx context.Context, salesOrderID, invoiceID string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	// The invoice's foreign key is (tenant_id, invoice_id): another shop's
	// invoice is refused by the database.
	var ids []string
	if err := tx.Raw(`UPDATE sales_order_refunds SET invoice_id = ?
		WHERE sales_order_id = ? AND invoice_id IS NULL
		RETURNING id`, invoiceID, salesOrderID).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.LinkInvoice: %w", err)
	}
	return ids, nil
}

func (r *SalesOrderRefundRepo) LinkPayment(ctx context.Context, refundID, paymentID string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	// Checked first: a refused update would abort the caller's
	// transaction. The unique index still holds against a race.
	var taken int64
	if err := tx.Model(&salesOrderRefundModel{}).Where("invoice_payment_id = ? AND id <> ?", paymentID, refundID).
		Count(&taken).Error; err != nil {
		return false, fmt.Errorf("salesOrderRefundRepo.LinkPayment: %w", err)
	}
	if taken > 0 {
		return false, omsDomain.ErrRefundPaymentLinked
	}
	// Only a payment of the refund's own invoice, so of its own shop.
	res := tx.Exec(`UPDATE sales_order_refunds sr SET invoice_payment_id = ip.id
		FROM invoice_payments ip
		WHERE sr.id = ? AND sr.invoice_payment_id IS NULL AND ip.id = ?
		  AND ip.invoice_id = sr.invoice_id AND ip.tenant_id = sr.tenant_id`, refundID, paymentID)
	var pgErr *pgconn.PgError
	if errors.As(res.Error, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "sales_order_refunds_invoice_payment_key" {
		return false, omsDomain.ErrRefundPaymentLinked
	}
	if res.Error != nil {
		return false, fmt.Errorf("salesOrderRefundRepo.LinkPayment: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *SalesOrderRefundRepo) UnlinkPayment(ctx context.Context, paymentID string) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var ids []string
	if err := tx.Raw(`UPDATE sales_order_refunds SET invoice_payment_id = NULL WHERE invoice_payment_id = ? RETURNING id`, paymentID).
		Scan(&ids).Error; err != nil {
		return "", fmt.Errorf("salesOrderRefundRepo.UnlinkPayment: %w", err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// goodsColumn is the refund's goods value as stored: NULL when it is the
// amount (every refund before #335 reads back the same way).
func goodsColumn(r omsDomain.SalesOrderRefund) *int64 {
	if r.GoodsMinorUnits == 0 || r.GoodsMinorUnits == r.AmountMinorUnits {
		return nil
	}
	g := r.GoodsMinorUnits
	return &g
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
