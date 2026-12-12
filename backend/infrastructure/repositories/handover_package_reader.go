package repositories

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// HandoverPackageReader is the handover's read model: an active label
// (shipment) with its order's latest finished packing, whether it is
// already in a handover, and the courier its order is assigned to.
type HandoverPackageReader struct{ db *gorm.DB }

var _ shippingDomain.HandoverPackageReader = (*HandoverPackageReader)(nil)

func NewHandoverPackageReader(db *gorm.DB) *HandoverPackageReader {
	return &HandoverPackageReader{db: db}
}

type handoverPackageRow struct {
	ShipmentID       string     `gorm:"column:shipment_id"`
	SalesOrderID     string     `gorm:"column:sales_order_id"`
	OrderNumber      string     `gorm:"column:order_number"`
	OrderStatus      string     `gorm:"column:order_status"`
	Barcode          string     `gorm:"column:barcode"`
	Carrier          int        `gorm:"column:carrier"`
	RecipientPerson  string     `gorm:"column:recipient_person"`
	RecipientCompany string     `gorm:"column:recipient_company"`
	PostalCode       string     `gorm:"column:recipient_postal_code"`
	City             string     `gorm:"column:recipient_city"`
	PackedAt         *time.Time `gorm:"column:packed_at"`
	HandedOver       bool       `gorm:"column:handed_over"`
	CourierID        *string    `gorm:"column:courier_id"`
}

const handoverPackageSelect = `s.id AS shipment_id, s.sales_order_id, so.number AS order_number, so.status AS order_status,
	s.barcode, s.carrier, s.recipient_person, s.recipient_company, s.recipient_postal_code, s.recipient_city,
	packing.packed_at, EXISTS (SELECT 1 FROM handover_items hi WHERE hi.shipment_id = s.id) AS handed_over, da.courier_id`

// handoverPackageFrom: packing is the order's latest finished packing
// session (none: packed_at is NULL).
const handoverPackageFrom = `shipments s
	JOIN sales_orders so ON so.id = s.sales_order_id
	LEFT JOIN LATERAL (
		SELECT ps.completed_at AS packed_at FROM packing_sessions ps
		WHERE ps.sales_order_id = s.sales_order_id AND ps.status = 'completed' AND ps.completed_at IS NOT NULL
		ORDER BY ps.completed_at DESC LIMIT 1
	) packing ON TRUE
	LEFT JOIN delivery_assignments da ON da.sales_order_id = s.sales_order_id`

// closedOrderStatuses: an order in one of these is gone (shipped, done or
// called off) and never waits for a handover.
var closedOrderStatuses = []string{
	string(omsDomain.SalesOrderStatusShipped), string(omsDomain.SalesOrderStatusCompleted),
	string(omsDomain.SalesOrderStatusCancelled), string(omsDomain.SalesOrderStatusRefunded), string(omsDomain.SalesOrderStatusFailed),
}

var cancelledOrderStatuses = map[string]bool{
	string(omsDomain.SalesOrderStatusCancelled): true, string(omsDomain.SalesOrderStatusRefunded): true, string(omsDomain.SalesOrderStatusFailed): true,
}

func (r *HandoverPackageReader) base(ctx context.Context) (*gorm.DB, error) {
	tx, err := shippingTx(ctx, "handoverPackageReader")
	if err != nil {
		return nil, err
	}
	return tx.Table(handoverPackageFrom).Where("s.cancelled_at IS NULL"), nil
}

func (r *HandoverPackageReader) ListReady(ctx context.Context, f shippingDomain.HandoverReadyFilter, limit, offset int) ([]shippingDomain.HandoverPackage, int64, error) {
	q, err := r.base(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Where("packing.packed_at IS NOT NULL").
		Where("NOT EXISTS (SELECT 1 FROM handover_items hi WHERE hi.shipment_id = s.id)").
		Where("so.status NOT IN ?", closedOrderStatuses).
		Where("s.carrier IN ?", carrierInts(f.Handler.LabelCarriers()))
	if f.Handler.IsCourier() {
		q = q.Where("(da.courier_id IS NULL OR da.courier_id = ?)", f.Handler.CourierID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		pattern := "%" + s + "%"
		q = q.Where("(so.number ILIKE ? OR s.barcode ILIKE ? OR unaccent(s.recipient_person) ILIKE unaccent(?) OR "+
			"unaccent(s.recipient_company) ILIKE unaccent(?) OR replace(s.recipient_postal_code, ' ', '') ILIKE replace(?, ' ', ''))",
			pattern, pattern, pattern, pattern, pattern)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("handoverPackageReader.ListReady: count: %w", err)
	}
	var rows []handoverPackageRow
	if err := q.Select(handoverPackageSelect).Order("packing.packed_at DESC, s.id").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("handoverPackageReader.ListReady: %w", err)
	}
	return toHandoverPackages(rows), total, nil
}

func (r *HandoverPackageReader) FindByCode(ctx context.Context, code string) ([]shippingDomain.HandoverPackage, error) {
	q, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	number := strings.TrimPrefix(code, "#")
	var rows []handoverPackageRow
	if err := q.Where("(upper(s.barcode) = upper(?) OR so.number = ?)", code, number).
		Select(handoverPackageSelect).Order("s.created_at DESC").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("handoverPackageReader.FindByCode: %w", err)
	}
	return toHandoverPackages(rows), nil
}

func (r *HandoverPackageReader) FindByShipmentIDs(ctx context.Context, ids []string) ([]shippingDomain.HandoverPackage, error) {
	q, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	var rows []handoverPackageRow
	if err := q.Where("s.id IN ?", ids).Select(handoverPackageSelect).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("handoverPackageReader.FindByShipmentIDs: %w", err)
	}
	byID := make(map[string]shippingDomain.HandoverPackage, len(rows))
	for _, p := range toHandoverPackages(rows) {
		byID[p.ShipmentID] = p
	}
	out := make([]shippingDomain.HandoverPackage, 0, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func carrierInts(cs []shippingDomain.Carrier) []int {
	out := make([]int, len(cs))
	for i, c := range cs {
		out[i] = int(c)
	}
	return out
}

func toHandoverPackages(rows []handoverPackageRow) []shippingDomain.HandoverPackage {
	out := make([]shippingDomain.HandoverPackage, len(rows))
	for i, row := range rows {
		name := strings.TrimSpace(row.RecipientPerson)
		if name == "" {
			name = row.RecipientCompany
		}
		p := shippingDomain.HandoverPackage{
			ShipmentID: row.ShipmentID, SalesOrderID: row.SalesOrderID, OrderNumber: row.OrderNumber, Barcode: row.Barcode,
			Carrier: shippingDomain.Carrier(row.Carrier), RecipientName: name, PostalCode: row.PostalCode, City: row.City,
			Packed: row.PackedAt != nil, HandedOver: row.HandedOver, OrderCancelled: cancelledOrderStatuses[row.OrderStatus],
		}
		if row.PackedAt != nil {
			p.PackedAt = *row.PackedAt
		}
		if row.CourierID != nil {
			p.CourierID = *row.CourierID
		}
		out[i] = p
	}
	return out
}
