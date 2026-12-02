package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type bolVariantOverrideModel struct {
	ID                    string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID              string `gorm:"not null;type:uuid"`
	VariantID             string `gorm:"not null;type:uuid"`
	ConnectionID          string `gorm:"not null;type:uuid"`
	EANOverride           *string
	NameOverride          *string
	CustomPriceMinorUnits *int64
	ReferenceOverride     *string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (bolVariantOverrideModel) TableName() string { return "bol_variant_overrides" }

// BolVariantOverrideRepo stores channelsDomain.BolVariantOverride rows.
type BolVariantOverrideRepo struct{ db *gorm.DB }

func NewBolVariantOverrideRepo(db *gorm.DB) *BolVariantOverrideRepo {
	return &BolVariantOverrideRepo{db: db}
}

func (r *BolVariantOverrideRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("bolVariantOverride: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *BolVariantOverrideRepo) ListByProductAndConnection(ctx context.Context, productID, connectionID string) ([]channelsDomain.BolVariantOverride, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []bolVariantOverrideModel
	err = tx.Where("connection_id = ? AND variant_id IN (SELECT id FROM variants WHERE product_id = ?)", connectionID, productID).
		Order("created_at").Find(&ms).Error
	if err != nil {
		return nil, fmt.Errorf("bolVariantOverrideRepo.ListByProductAndConnection: %w", err)
	}
	out := make([]channelsDomain.BolVariantOverride, len(ms))
	for i, m := range ms {
		out[i] = channelsDomain.BolVariantOverride{
			ID: m.ID, TenantID: m.TenantID, VariantID: m.VariantID, ConnectionID: m.ConnectionID,
			EANOverride: m.EANOverride, NameOverride: m.NameOverride, CustomPriceMinorUnits: m.CustomPriceMinorUnits,
			ReferenceOverride: m.ReferenceOverride, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		}
	}
	return out, nil
}

// Save inserts or updates by the (variant_id, connection_id) unique
// constraint (migration 900).
func (r *BolVariantOverrideRepo) Save(ctx context.Context, o *channelsDomain.BolVariantOverride) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := bolVariantOverrideModel{
		TenantID: o.TenantID, VariantID: o.VariantID, ConnectionID: o.ConnectionID,
		EANOverride: o.EANOverride, NameOverride: o.NameOverride, CustomPriceMinorUnits: o.CustomPriceMinorUnits,
		ReferenceOverride: o.ReferenceOverride, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "variant_id"}, {Name: "connection_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"ean_override", "name_override", "custom_price_minor_units", "reference_override", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("bolVariantOverrideRepo.Save: %w", err)
	}
	o.ID = m.ID
	return nil
}

func (r *BolVariantOverrideRepo) Delete(ctx context.Context, variantID, connectionID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("variant_id = ? AND connection_id = ?", variantID, connectionID).Delete(&bolVariantOverrideModel{}).Error; err != nil {
		return fmt.Errorf("bolVariantOverrideRepo.Delete: %w", err)
	}
	return nil
}
