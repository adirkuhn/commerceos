package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type salesOrderLineItemModel struct {
	ID           string  `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID     string  `gorm:"not null;type:uuid"`
	SalesOrderID string  `gorm:"column:sales_order_id;not null;type:uuid"`
	SKUID        *string `gorm:"column:sku_id;type:uuid"`
	Name         string
	SKUCode      string `gorm:"column:sku_code"`
	Barcode      string `gorm:"column:barcode"`
	// ChannelReference is NULL in the table when empty.
	ChannelReference *string `gorm:"column:channel_reference"`
	// ChannelLineID is NULL in the table when empty.
	ChannelLineID *string `gorm:"column:channel_line_id"`
	Quantity      int64   `gorm:"not null"`
	WeightGrams   *int64  `gorm:"column:weight_grams"`
	StockStatus   string  `gorm:"column:stock_status;not null;default:decremented"`

	PriceMinorUnits       int64   `gorm:"not null;default:0"`
	SubtotalMinorUnits    int64   `gorm:"not null;default:0"`
	SubtotalTaxMinorUnits int64   `gorm:"not null;default:0"`
	TotalMinorUnits       int64   `gorm:"not null;default:0"`
	TotalTaxMinorUnits    int64   `gorm:"not null;default:0"`
	VATCodeID             *string `gorm:"column:vat_code_id;type:uuid"`
	LedgerAccountID       *string `gorm:"column:ledger_account_id;type:uuid"`
	Kind                  string  `gorm:"column:kind;not null;default:product"`
	TotalIncludesTax      bool    `gorm:"column:total_includes_tax;not null;default:false"`
	AddedAfterCheckout    bool    `gorm:"column:added_after_checkout;not null;default:false"`

	RefundedQuantity         int64 `gorm:"column:refunded_quantity;not null;default:0"`
	RefundedAmountMinorUnits int64 `gorm:"column:refunded_amount_minor_units;not null;default:0"`

	SoldExpiryDate *time.Time `gorm:"column:sold_expiry_date;type:date"`

	CostAtSaleMinorUnits *int64 `gorm:"column:cost_at_sale_minor_units"`
	CogsMinorUnits       *int64 `gorm:"column:cogs_minor_units"`

	CreatedAt time.Time
}

func (salesOrderLineItemModel) TableName() string { return "sales_order_line_items" }

// ── SalesOrderLineItemRepo ───────────────────────────────────────────────────

type SalesOrderLineItemRepo struct{ db *gorm.DB }

func NewSalesOrderLineItemRepo(db *gorm.DB) *SalesOrderLineItemRepo {
	return &SalesOrderLineItemRepo{db: db}
}

func (r *SalesOrderLineItemRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("salesOrderLineItemRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SalesOrderLineItemRepo) Create(ctx context.Context, li *omsDomain.SalesOrderLineItem) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	stockStatus := li.StockStatus
	if stockStatus == "" {
		stockStatus = omsDomain.StockStatusDecremented
	}
	m := salesOrderLineItemModel{
		TenantID: li.TenantID, SalesOrderID: li.SalesOrderID, SKUID: li.SKUID,
		Name: li.Name, SKUCode: li.SKUCode, Barcode: li.Barcode, Quantity: li.Quantity, WeightGrams: li.WeightGrams,
		ChannelReference: nilIfEmpty(li.ChannelReference), ChannelLineID: nilIfEmpty(li.ChannelLineID),
		StockStatus:     string(stockStatus),
		PriceMinorUnits: li.PriceMinorUnits, SubtotalMinorUnits: li.SubtotalMinorUnits,
		SubtotalTaxMinorUnits: li.SubtotalTaxMinorUnits, TotalMinorUnits: li.TotalMinorUnits,
		TotalTaxMinorUnits: li.TotalTaxMinorUnits, VATCodeID: li.VATCodeID, LedgerAccountID: li.LedgerAccountID, Kind: string(li.KindOrProduct()), TotalIncludesTax: li.TotalIncludesTax, AddedAfterCheckout: li.AddedAfterCheckout, CreatedAt: li.CreatedAt,
		RefundedQuantity: li.RefundedQuantity, RefundedAmountMinorUnits: li.RefundedAmountMinorUnits,
		SoldExpiryDate: li.SoldExpiryDate,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("salesOrderLineItemRepo.Create: %w", lineCategoryError(err))
	}
	li.ID = m.ID
	return nil
}

func (r *SalesOrderLineItemRepo) FindByID(ctx context.Context, id string) (*omsDomain.SalesOrderLineItem, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderLineItemModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, omsDomain.ErrSalesOrderLineItemNotFound
		}
		return nil, fmt.Errorf("salesOrderLineItemRepo.FindByID: %w", err)
	}
	return toSalesOrderLineItemDomain(m), nil
}

func (r *SalesOrderLineItemRepo) Update(ctx context.Context, id string, fields map[string]any) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&salesOrderLineItemModel{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return fmt.Errorf("salesOrderLineItemRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrSalesOrderLineItemNotFound
	}
	return nil
}

func toSalesOrderLineItemDomain(m salesOrderLineItemModel) *omsDomain.SalesOrderLineItem {
	return &omsDomain.SalesOrderLineItem{
		ID: m.ID, TenantID: m.TenantID, SalesOrderID: m.SalesOrderID, SKUID: m.SKUID,
		Name: m.Name, SKUCode: m.SKUCode, Barcode: m.Barcode, Quantity: m.Quantity, WeightGrams: m.WeightGrams,
		ChannelReference: derefString(m.ChannelReference), ChannelLineID: derefString(m.ChannelLineID),
		StockStatus:     omsDomain.StockStatus(m.StockStatus),
		PriceMinorUnits: m.PriceMinorUnits, SubtotalMinorUnits: m.SubtotalMinorUnits,
		SubtotalTaxMinorUnits: m.SubtotalTaxMinorUnits, TotalMinorUnits: m.TotalMinorUnits,
		TotalTaxMinorUnits: m.TotalTaxMinorUnits, VATCodeID: m.VATCodeID, LedgerAccountID: m.LedgerAccountID, Kind: omsDomain.LineKind(m.Kind), TotalIncludesTax: m.TotalIncludesTax, AddedAfterCheckout: m.AddedAfterCheckout, CreatedAt: m.CreatedAt,
		RefundedQuantity: m.RefundedQuantity, RefundedAmountMinorUnits: m.RefundedAmountMinorUnits,
		SoldExpiryDate:       m.SoldExpiryDate,
		CostAtSaleMinorUnits: m.CostAtSaleMinorUnits, CogsMinorUnits: m.CogsMinorUnits,
	}
}

// goodsKinds are the kinds ListBySalesOrder returns: what stock, picking,
// packing and the channels work with.
var goodsKinds = []string{string(omsDomain.LineKindProduct), string(omsDomain.LineKindFree)}

// chargeKinds are the kinds of an order's charges, as the partial index
// sales_order_line_items_charges_idx names them.
var chargeKinds = []string{string(omsDomain.LineKindShipping), string(omsDomain.LineKindFee)}

// ListBySalesOrder is an order's goods lines (products and free lines),
// not its charges: see ListAllBySalesOrder.
func (r *SalesOrderLineItemRepo) ListBySalesOrder(ctx context.Context, salesOrderID string) ([]omsDomain.SalesOrderLineItem, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderLineItemModel
	if err := tx.Where("sales_order_id = ? AND kind IN ?", salesOrderID, goodsKinds).Order("created_at asc").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemRepo.ListBySalesOrder: %w", err)
	}
	return toSalesOrderLineItemsDomain(rows), nil
}

// ListAllBySalesOrder is every line of an order: its goods, then its
// charges (shipping, fees), each in the order they were made.
func (r *SalesOrderLineItemRepo) ListAllBySalesOrder(ctx context.Context, salesOrderID string) ([]omsDomain.SalesOrderLineItem, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderLineItemModel
	if err := tx.Where("sales_order_id = ?", salesOrderID).
		Order("kind IN ('shipping', 'fee') ASC, created_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemRepo.ListAllBySalesOrder: %w", err)
	}
	return toSalesOrderLineItemsDomain(rows), nil
}

// ChargeTotalsBySalesOrders adds up the charge lines of a page of orders
// in one query (the partial charges index); an order without charges is
// not in the map.
func (r *SalesOrderLineItemRepo) ChargeTotalsBySalesOrders(ctx context.Context, salesOrderIDs []string) (map[string]omsDomain.ChargeTotals, error) {
	out := map[string]omsDomain.ChargeTotals{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		SalesOrderID string
		Kind         string
		Total        int64
		Names        string
	}
	if err := ownTenant(ctx, tx.Model(&salesOrderLineItemModel{})).
		Select("sales_order_id, kind, SUM(total_minor_units) AS total, "+
			"COALESCE(string_agg(DISTINCT NULLIF(btrim(name), ''), ', '), '') AS names").
		Where("sales_order_id IN ? AND kind IN ?", salesOrderIDs, chargeKinds).
		Group("sales_order_id, kind").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemRepo.ChargeTotalsBySalesOrders: %w", err)
	}
	for _, row := range rows {
		t := out[row.SalesOrderID]
		switch omsDomain.LineKind(row.Kind) {
		case omsDomain.LineKindShipping:
			t.ShippingMinorUnits = row.Total
		case omsDomain.LineKindFee:
			t.FeeMinorUnits, t.FeeLabel = row.Total, row.Names
		}
		out[row.SalesOrderID] = t
	}
	return out, nil
}

func toSalesOrderLineItemsDomain(rows []salesOrderLineItemModel) []omsDomain.SalesOrderLineItem {
	out := make([]omsDomain.SalesOrderLineItem, len(rows))
	for i, m := range rows {
		out[i] = *toSalesOrderLineItemDomain(m)
	}
	return out
}

func (r *SalesOrderLineItemRepo) DeleteBySalesOrder(ctx context.Context, salesOrderID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("sales_order_id = ?", salesOrderID).Delete(&salesOrderLineItemModel{}).Error; err != nil {
		return fmt.Errorf("salesOrderLineItemRepo.DeleteBySalesOrder: %w", err)
	}
	return nil
}

// ── SalesOrderLineItemStockMovementRepo ─────────────────────────────────────

type salesOrderLineItemStockMovementModel struct {
	ID                   string  `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID             string  `gorm:"not null;type:uuid"`
	SalesOrderLineItemID string  `gorm:"column:sales_order_line_item_id;not null;type:uuid"`
	StockMovementID      string  `gorm:"column:stock_movement_id;not null;type:uuid"`
	BatchID              *string `gorm:"column:batch_id;type:uuid"`
	QuantityDelta        int64   `gorm:"column:quantity_delta;not null;default:0"`
	CreatedAt            time.Time
}

func (salesOrderLineItemStockMovementModel) TableName() string {
	return "sales_order_line_item_stock_movements"
}

type SalesOrderLineItemStockMovementRepo struct{ db *gorm.DB }

func NewSalesOrderLineItemStockMovementRepo(db *gorm.DB) *SalesOrderLineItemStockMovementRepo {
	return &SalesOrderLineItemStockMovementRepo{db: db}
}

func (r *SalesOrderLineItemStockMovementRepo) Create(ctx context.Context, l *omsDomain.SalesOrderLineItemStockMovement) error {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return errors.New("salesOrderLineItemStockMovementRepo: operation called outside a transaction")
	}
	m := salesOrderLineItemStockMovementModel{
		TenantID: l.TenantID, SalesOrderLineItemID: l.SalesOrderLineItemID,
		StockMovementID: l.StockMovementID, BatchID: l.BatchID, QuantityDelta: l.QuantityDelta,
		CreatedAt: l.CreatedAt,
	}
	if err := tx.WithContext(ctx).Create(&m).Error; err != nil {
		return fmt.Errorf("salesOrderLineItemStockMovementRepo.Create: %w", err)
	}
	l.ID = m.ID
	return nil
}

func (r *SalesOrderLineItemStockMovementRepo) ListByLineItem(ctx context.Context, lineItemID string) ([]omsDomain.SalesOrderLineItemStockMovement, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("salesOrderLineItemStockMovementRepo: operation called outside a transaction")
	}
	var rows []salesOrderLineItemStockMovementModel
	if err := tx.WithContext(ctx).Where("sales_order_line_item_id = ?", lineItemID).
		Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemStockMovementRepo.ListByLineItem: %w", err)
	}
	out := make([]omsDomain.SalesOrderLineItemStockMovement, len(rows))
	for i, r := range rows {
		out[i] = omsDomain.SalesOrderLineItemStockMovement{
			ID: r.ID, TenantID: r.TenantID, SalesOrderLineItemID: r.SalesOrderLineItemID,
			StockMovementID: r.StockMovementID, BatchID: r.BatchID, QuantityDelta: r.QuantityDelta,
			CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// BatchesByLineItems: see omsDomain.LineItemBatchReader. One query for
// every line: the link rows (indexed on sales_order_line_item_id) joined
// to their batch by its key, netted per line and batch.
func (r *SalesOrderLineItemStockMovementRepo) BatchesByLineItems(ctx context.Context, lineItemIDs []string) (map[string][]omsDomain.LineItemBatch, error) {
	out := map[string][]omsDomain.LineItemBatch{}
	if len(lineItemIDs) == 0 {
		return out, nil
	}
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("salesOrderLineItemStockMovementRepo: operation called outside a transaction")
	}
	var rows []struct {
		LineItemID string
		BatchID    string
		LotNumber  string
		ExpiryDate *time.Time
		Quantity   int64
	}
	if err := tx.WithContext(ctx).Raw(`SELECT l.sales_order_line_item_id AS line_item_id, b.id AS batch_id, b.lot_number, b.expiry_date,
		-SUM(l.quantity_delta) AS quantity
		FROM sales_order_line_item_stock_movements l
		JOIN batches b ON b.id = l.batch_id
		WHERE l.sales_order_line_item_id IN ?
		GROUP BY l.sales_order_line_item_id, b.id, b.lot_number, b.expiry_date
		HAVING SUM(l.quantity_delta) < 0
		ORDER BY l.sales_order_line_item_id, b.expiry_date ASC NULLS LAST, b.lot_number, b.id`, lineItemIDs).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemStockMovementRepo.BatchesByLineItems: %w", err)
	}
	for _, row := range rows {
		out[row.LineItemID] = append(out[row.LineItemID], omsDomain.LineItemBatch{
			LineItemID: row.LineItemID, BatchID: row.BatchID, LotNumber: row.LotNumber, ExpiryDate: row.ExpiryDate, Quantity: row.Quantity,
		})
	}
	return out, nil
}

func (r *SalesOrderLineItemStockMovementRepo) ExistsForLineItem(ctx context.Context, lineItemID string) (bool, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return false, errors.New("salesOrderLineItemStockMovementRepo: operation called outside a transaction")
	}
	var count int64
	if err := tx.WithContext(ctx).Model(&salesOrderLineItemStockMovementModel{}).
		Where("sales_order_line_item_id = ?", lineItemID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("salesOrderLineItemStockMovementRepo.ExistsForLineItem: %w", err)
	}
	return count > 0, nil
}
