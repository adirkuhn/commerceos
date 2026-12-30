package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/tracking"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type shipmentCarrierEventModel struct {
	TenantID    string    `gorm:"column:tenant_id;type:uuid"`
	ShipmentID  string    `gorm:"column:shipment_id;type:uuid;primaryKey"`
	Code        string    `gorm:"column:code;primaryKey"`
	Status      int       `gorm:"column:status"`
	Description string    `gorm:"column:description"`
	Place       string    `gorm:"column:place"`
	OccurredAt  time.Time `gorm:"column:occurred_at;primaryKey"`
}

func (shipmentCarrierEventModel) TableName() string { return "shipment_carrier_events" }

// CarrierEventRepo -- see shippingDomain.CarrierEventRepository (#407).
type CarrierEventRepo struct{}

func NewCarrierEventRepo() *CarrierEventRepo { return &CarrierEventRepo{} }

func (r *CarrierEventRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("carrierEventRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// AddNew inserts the events, skipping each one already stored: the same
// code at the same time (the table's key).
func (r *CarrierEventRepo) AddNew(ctx context.Context, shipmentID string, events []tracking.Event) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	seen := map[string]bool{}
	ms := make([]shipmentCarrierEventModel, 0, len(events))
	for _, e := range events {
		if seen[e.Key()] {
			continue
		}
		seen[e.Key()] = true
		ms = append(ms, shipmentCarrierEventModel{
			TenantID: tenantID, ShipmentID: shipmentID, Code: e.Code, Status: e.Status,
			Description: e.Description, Place: e.Place, OccurredAt: e.At,
		})
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ms).Error; err != nil {
		return fmt.Errorf("carrierEventRepo.AddNew: %w", err)
	}
	return nil
}

// ListByShipmentID is newest first; events at the same time in the order
// they were stored.
func (r *CarrierEventRepo) ListByShipmentID(ctx context.Context, shipmentID string) ([]tracking.Event, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []shipmentCarrierEventModel
	if err := tx.Where("shipment_id = ?", shipmentID).Order("occurred_at DESC, recorded_at DESC, code").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("carrierEventRepo.ListByShipmentID: %w", err)
	}
	out := make([]tracking.Event, len(ms))
	for i, m := range ms {
		out[i] = tracking.Event{Code: m.Code, Status: m.Status, Description: m.Description, Place: m.Place, At: m.OccurredAt}
	}
	return out, nil
}
