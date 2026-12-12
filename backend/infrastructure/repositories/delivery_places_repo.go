package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type deliveryPlaceModel struct {
	TenantID  string `gorm:"primaryKey;type:uuid"`
	PlaceKey  string `gorm:"primaryKey;column:place_key"`
	Lon       float64
	Lat       float64
	UpdatedAt time.Time
}

func (deliveryPlaceModel) TableName() string { return "delivery_places" }

// DeliveryPlacesRepo keeps where delivery addresses are on the map.
type DeliveryPlacesRepo struct{ db *gorm.DB }

var _ deliveriesDomain.PlaceCache = (*DeliveryPlacesRepo)(nil)

func NewDeliveryPlacesRepo(db *gorm.DB) *DeliveryPlacesRepo { return &DeliveryPlacesRepo{db: db} }

func (r *DeliveryPlacesRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("deliveryPlacesRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *DeliveryPlacesRepo) Get(ctx context.Context, keys []string) (map[string]deliveriesDomain.Point, error) {
	out := map[string]deliveriesDomain.Point{}
	if len(keys) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []deliveryPlaceModel
	if err := tx.Where("place_key IN ?", keys).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("deliveryPlacesRepo.Get: %w", err)
	}
	for _, m := range rows {
		out[m.PlaceKey] = deliveriesDomain.Point{Lon: m.Lon, Lat: m.Lat}
	}
	return out, nil
}

func (r *DeliveryPlacesRepo) Put(ctx context.Context, key string, p deliveriesDomain.Point, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := deliveryPlaceModel{TenantID: tenant.IDFromContext(ctx), PlaceKey: key, Lon: p.Lon, Lat: p.Lat, UpdatedAt: at}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "place_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"lon", "lat", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("deliveryPlacesRepo.Put: %w", err)
	}
	return nil
}
