package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type handoverModel struct {
	ID        string  `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string  `gorm:"type:uuid"`
	CourierID *string `gorm:"type:uuid"`
	Carrier   *string
	CreatedBy string
	CreatedAt time.Time
}

func (handoverModel) TableName() string { return "handovers" }

type handoverItemModel struct {
	TenantID      string `gorm:"type:uuid"`
	HandoverID    string `gorm:"primaryKey;type:uuid"`
	ShipmentID    string `gorm:"primaryKey;type:uuid"`
	SalesOrderID  string `gorm:"type:uuid"`
	Position      int
	OrderNumber   string
	Barcode       string
	RecipientName string
	PostalCode    string
	City          string
}

func (handoverItemModel) TableName() string { return "handover_items" }

// HandoverRepo stores handovers and their packages.
type HandoverRepo struct{ db *gorm.DB }

var _ shippingDomain.HandoverRepository = (*HandoverRepo)(nil)

func NewHandoverRepo(db *gorm.DB) *HandoverRepo { return &HandoverRepo{db: db} }

const handoverItemShipmentConstraint = "uq_handover_items_shipment"

func (r *HandoverRepo) Create(ctx context.Context, h *shippingDomain.Handover) error {
	tx, err := shippingTx(ctx, "handoverRepo")
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	m := handoverModel{TenantID: tenantID, CreatedBy: h.CreatedBy, CreatedAt: time.Now().UTC()}
	if h.Handler.IsCourier() {
		m.CourierID = &h.Handler.CourierID
	} else {
		carrier := string(h.Handler.Carrier)
		m.Carrier = &carrier
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("handoverRepo.Create: %w", err)
	}
	items := make([]handoverItemModel, len(h.Items))
	for i, it := range h.Items {
		items[i] = handoverItemModel{TenantID: tenantID, HandoverID: m.ID, ShipmentID: it.ShipmentID, SalesOrderID: it.SalesOrderID, Position: i,
			OrderNumber: it.OrderNumber, Barcode: it.Barcode, RecipientName: it.RecipientName, PostalCode: it.PostalCode, City: it.City}
	}
	if err := tx.Create(&items).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == handoverItemShipmentConstraint {
			return shippingDomain.ErrHandoverAlreadyHandedOver
		}
		return fmt.Errorf("handoverRepo.Create: items: %w", err)
	}
	h.ID, h.TenantID, h.CreatedAt = m.ID, tenantID, m.CreatedAt
	return nil
}

func (r *HandoverRepo) Get(ctx context.Context, id string) (*shippingDomain.Handover, error) {
	tx, err := shippingTx(ctx, "handoverRepo")
	if err != nil {
		return nil, err
	}
	var m handoverModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, shippingDomain.ErrHandoverNotFound
		}
		return nil, fmt.Errorf("handoverRepo.Get: %w", err)
	}
	out, err := r.withItems(tx, []handoverModel{m})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *HandoverRepo) ListSince(ctx context.Context, since time.Time, handler *shippingDomain.HandoverHandler) ([]shippingDomain.Handover, error) {
	tx, err := shippingTx(ctx, "handoverRepo")
	if err != nil {
		return nil, err
	}
	q := tx.Where("created_at >= ?", since)
	if handler != nil && handler.IsCourier() {
		q = q.Where("courier_id = ?", handler.CourierID)
	} else if handler != nil {
		q = q.Where("carrier = ?", string(handler.Carrier))
	}
	var ms []handoverModel
	if err := q.Order("created_at DESC").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("handoverRepo.ListSince: %w", err)
	}
	return r.withItems(tx, ms)
}

func (r *HandoverRepo) withItems(tx *gorm.DB, ms []handoverModel) ([]shippingDomain.Handover, error) {
	out := make([]shippingDomain.Handover, len(ms))
	if len(ms) == 0 {
		return out, nil
	}
	ids := make([]string, len(ms))
	at := make(map[string]int, len(ms))
	for i, m := range ms {
		ids[i], at[m.ID] = m.ID, i
		out[i] = shippingDomain.Handover{ID: m.ID, TenantID: m.TenantID, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}
		if m.CourierID != nil {
			out[i].Handler.CourierID = *m.CourierID
		}
		if m.Carrier != nil {
			out[i].Handler.Carrier = shippingDomain.CarrierKey(*m.Carrier)
		}
	}
	var items []handoverItemModel
	if err := tx.Where("handover_id IN ?", ids).Order("position").Find(&items).Error; err != nil {
		return nil, fmt.Errorf("handoverRepo: items: %w", err)
	}
	for _, it := range items {
		h := &out[at[it.HandoverID]]
		h.Items = append(h.Items, shippingDomain.HandoverItem{ShipmentID: it.ShipmentID, SalesOrderID: it.SalesOrderID, OrderNumber: it.OrderNumber,
			Barcode: it.Barcode, RecipientName: it.RecipientName, PostalCode: it.PostalCode, City: it.City})
	}
	return out, nil
}
