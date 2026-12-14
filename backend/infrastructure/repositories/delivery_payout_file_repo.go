package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

type deliveryPayoutFileModel struct {
	ID          string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID    string `gorm:"type:uuid"`
	PayoutID    string `gorm:"type:uuid"`
	FileName    string
	ContentType string
	SizeBytes   int64
	URL         string `gorm:"column:url"`
	UploadedAt  time.Time
}

func (deliveryPayoutFileModel) TableName() string { return "delivery_payout_files" }

func (m deliveryPayoutFileModel) toDomain() deliveriesDomain.PayoutFile {
	return deliveriesDomain.PayoutFile{
		ID: m.ID, TenantID: m.TenantID, PayoutID: m.PayoutID, FileName: m.FileName,
		ContentType: m.ContentType, SizeBytes: m.SizeBytes, URL: m.URL, UploadedAt: m.UploadedAt,
	}
}

func (r *DeliveryPayoutRepo) AddFile(ctx context.Context, f *deliveriesDomain.PayoutFile) error {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return err
	}
	m := deliveryPayoutFileModel{
		TenantID: f.TenantID, PayoutID: f.PayoutID, FileName: f.FileName, ContentType: f.ContentType,
		SizeBytes: f.SizeBytes, URL: f.URL, UploadedAt: f.UploadedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("deliveryPayoutRepo.AddFile: %w", err)
	}
	f.ID = m.ID
	return nil
}

func (r *DeliveryPayoutRepo) GetFile(ctx context.Context, payoutID, fileID string) (*deliveriesDomain.PayoutFile, error) {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return nil, err
	}
	var m deliveryPayoutFileModel
	err = tx.Where("id = ? AND payout_id = ?", fileID, payoutID).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, deliveriesDomain.ErrPayoutFileNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("deliveryPayoutRepo.GetFile: %w", err)
	}
	f := m.toDomain()
	return &f, nil
}

func (r *DeliveryPayoutRepo) RemoveFile(ctx context.Context, payoutID, fileID string) error {
	tx, err := deliveriesTx(ctx, "deliveryPayoutRepo")
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND payout_id = ?", fileID, payoutID).Delete(&deliveryPayoutFileModel{})
	if res.Error != nil {
		return fmt.Errorf("deliveryPayoutRepo.RemoveFile: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return deliveriesDomain.ErrPayoutFileNotFound
	}
	return nil
}
