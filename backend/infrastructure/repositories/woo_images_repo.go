package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// WooImagesRepo is what each WooCommerce shop already has of a product's
// images (#389): woo_media_images and woo_product_images_sent.
type WooImagesRepo struct{}

func NewWooImagesRepo() *WooImagesRepo { return &WooImagesRepo{} }

type wooMediaImageModel struct {
	TenantID     string    `gorm:"column:tenant_id"`
	ConnectionID string    `gorm:"column:connection_id;primaryKey"`
	MediaID      string    `gorm:"column:media_id;primaryKey"`
	WooImageID   int       `gorm:"column:woo_image_id"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (wooMediaImageModel) TableName() string { return "woo_media_images" }

type wooProductImagesSentModel struct {
	TenantID     string    `gorm:"column:tenant_id"`
	ConnectionID string    `gorm:"column:connection_id;primaryKey"`
	ExternalID   string    `gorm:"column:external_id;primaryKey"`
	Fingerprint  string    `gorm:"column:fingerprint"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (wooProductImagesSentModel) TableName() string { return "woo_product_images_sent" }

func (r *WooImagesRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("wooImages: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// ImageIDs is the shop's image id of each of mediaIDs it has one for.
func (r *WooImagesRepo) ImageIDs(ctx context.Context, connectionID string, mediaIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(mediaIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []wooMediaImageModel
	if err := tx.Where("connection_id = ? AND media_id IN ?", connectionID, mediaIDs).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("wooImages.ImageIDs: %w", err)
	}
	for _, row := range rows {
		out[row.MediaID] = row.WooImageID
	}
	return out, nil
}

// SaveImageIDs keeps (or replaces) the shop's image id per media item.
func (r *WooImagesRepo) SaveImageIDs(ctx context.Context, connectionID string, ids map[string]int) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	rows := make([]wooMediaImageModel, 0, len(ids))
	for media, id := range ids {
		rows = append(rows, wooMediaImageModel{TenantID: tenant.IDFromContext(ctx), ConnectionID: connectionID, MediaID: media, WooImageID: id, UpdatedAt: now})
	}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "connection_id"}, {Name: "media_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"woo_image_id", "updated_at"}),
	}).Create(&rows).Error
	if err != nil {
		return fmt.Errorf("wooImages.SaveImageIDs: %w", err)
	}
	return nil
}

// ForgetImageIDs drops the ids of mediaIDs, which the shop no longer has.
func (r *WooImagesRepo) ForgetImageIDs(ctx context.Context, connectionID string, mediaIDs []string) error {
	if len(mediaIDs) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("connection_id = ? AND media_id IN ?", connectionID, mediaIDs).Delete(&wooMediaImageModel{}).Error; err != nil {
		return fmt.Errorf("wooImages.ForgetImageIDs: %w", err)
	}
	return nil
}

// SentImages is the fingerprint last sent to the Woo product; found false
// when nothing was ever sent from here.
func (r *WooImagesRepo) SentImages(ctx context.Context, connectionID, externalID string) (string, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var rows []wooProductImagesSentModel
	if err := tx.Where("connection_id = ? AND external_id = ?", connectionID, externalID).Limit(1).Find(&rows).Error; err != nil {
		return "", false, fmt.Errorf("wooImages.SentImages: %w", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return rows[0].Fingerprint, true, nil
}

// SaveSentImages keeps what was last sent to the Woo product.
func (r *WooImagesRepo) SaveSentImages(ctx context.Context, connectionID, externalID, fingerprint string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	row := wooProductImagesSentModel{TenantID: tenant.IDFromContext(ctx), ConnectionID: connectionID, ExternalID: externalID,
		Fingerprint: fingerprint, UpdatedAt: time.Now()}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "connection_id"}, {Name: "external_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"fingerprint", "updated_at"}),
	}).Create(&row).Error
	if err != nil {
		return fmt.Errorf("wooImages.SaveSentImages: %w", err)
	}
	return nil
}
