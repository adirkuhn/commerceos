package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ShipmentMessageStageRepo keeps the stages each shipment's customer was
// told about (shipment_message_stages, #343).
type ShipmentMessageStageRepo struct{}

func NewShipmentMessageStageRepo() *ShipmentMessageStageRepo { return &ShipmentMessageStageRepo{} }

var _ shippingDomain.MessageStageRepository = (*ShipmentMessageStageRepo)(nil)

type shipmentMessageStageModel struct {
	TenantID   string `gorm:"column:tenant_id;type:uuid"`
	ShipmentID string `gorm:"column:shipment_id;type:uuid;primaryKey"`
	Stage      string `gorm:"column:stage;primaryKey"`
}

func (shipmentMessageStageModel) TableName() string { return "shipment_message_stages" }

func (ShipmentMessageStageRepo) Told(ctx context.Context, shipmentID string) ([]shippingDomain.MessageStage, error) {
	tx, err := stageTx(ctx)
	if err != nil {
		return nil, err
	}
	var stages []string
	if err := tx.Model(&shipmentMessageStageModel{}).Where("shipment_id = ?", shipmentID).Pluck("stage", &stages).Error; err != nil {
		return nil, fmt.Errorf("shipmentMessageStageRepo.Told: %w", err)
	}
	out := make([]shippingDomain.MessageStage, len(stages))
	for i, s := range stages {
		out[i] = shippingDomain.MessageStage(s)
	}
	return out, nil
}

func (ShipmentMessageStageRepo) Add(ctx context.Context, shipmentID string, stage shippingDomain.MessageStage) (bool, error) {
	tx, err := stageTx(ctx)
	if err != nil {
		return false, err
	}
	m := shipmentMessageStageModel{TenantID: tenant.IDFromContext(ctx), ShipmentID: shipmentID, Stage: string(stage)}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
	if res.Error != nil {
		return false, fmt.Errorf("shipmentMessageStageRepo.Add: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func stageTx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("shipmentMessageStageRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}
