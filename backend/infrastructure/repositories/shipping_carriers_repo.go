package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type shippingCarrierModel struct {
	ID        string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string `gorm:"type:uuid"`
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (shippingCarrierModel) TableName() string { return "shipping_carriers" }

func (m shippingCarrierModel) toDomain() shippingDomain.CustomCarrier {
	return shippingDomain.CustomCarrier{ID: m.ID, TenantID: m.TenantID, Name: m.Name, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// CustomCarrierRepo persists the shop's own carriers.
type CustomCarrierRepo struct{ db *gorm.DB }

var _ shippingDomain.CustomCarrierRepository = (*CustomCarrierRepo)(nil)

func NewCustomCarrierRepo(db *gorm.DB) *CustomCarrierRepo { return &CustomCarrierRepo{db: db} }

func shippingTx(ctx context.Context, repo string) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, fmt.Errorf("%s: operation called outside a transaction", repo)
	}
	return tx.WithContext(ctx), nil
}

// carrierNameConflict turns the unique (tenant, lower(name)) violation
// into the domain error.
func carrierNameConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "uq_shipping_carriers_tenant_name" {
		return shippingDomain.ErrCarrierNameTaken
	}
	return err
}

func (r *CustomCarrierRepo) List(ctx context.Context) ([]shippingDomain.CustomCarrier, error) {
	tx, err := shippingTx(ctx, "customCarrierRepo")
	if err != nil {
		return nil, err
	}
	var ms []shippingCarrierModel
	if err := tx.Order("LOWER(name), id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("customCarrierRepo.List: %w", err)
	}
	out := make([]shippingDomain.CustomCarrier, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toDomain())
	}
	return out, nil
}

func (r *CustomCarrierRepo) Get(ctx context.Context, id string) (*shippingDomain.CustomCarrier, error) {
	tx, err := shippingTx(ctx, "customCarrierRepo")
	if err != nil {
		return nil, err
	}
	var m shippingCarrierModel
	err = tx.Where("id = ?", id).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, shippingDomain.ErrCarrierNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("customCarrierRepo.Get: %w", err)
	}
	c := m.toDomain()
	return &c, nil
}

func (r *CustomCarrierRepo) Create(ctx context.Context, c *shippingDomain.CustomCarrier) error {
	tx, err := shippingTx(ctx, "customCarrierRepo")
	if err != nil {
		return err
	}
	m := shippingCarrierModel{TenantID: c.TenantID, Name: c.Name, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("customCarrierRepo.Create: %w", carrierNameConflict(err))
	}
	c.ID = m.ID
	return nil
}

func (r *CustomCarrierRepo) Update(ctx context.Context, c *shippingDomain.CustomCarrier) error {
	tx, err := shippingTx(ctx, "customCarrierRepo")
	if err != nil {
		return err
	}
	res := tx.Model(&shippingCarrierModel{}).Where("id = ?", c.ID).Updates(map[string]any{"name": c.Name, "updated_at": c.UpdatedAt})
	if res.Error != nil {
		return fmt.Errorf("customCarrierRepo.Update: %w", carrierNameConflict(res.Error))
	}
	if res.RowsAffected == 0 {
		return shippingDomain.ErrCarrierNotFound
	}
	return nil
}

func (r *CustomCarrierRepo) Delete(ctx context.Context, id string) error {
	tx, err := shippingTx(ctx, "customCarrierRepo")
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&shippingCarrierModel{})
	if res.Error != nil {
		return fmt.Errorf("customCarrierRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return shippingDomain.ErrCarrierNotFound
	}
	return nil
}
