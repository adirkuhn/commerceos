package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type shippingMethodMappingModel struct {
	ID             string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID       string    `gorm:"type:uuid"`
	ShippingMethod string    `gorm:"column:shipping_method"`
	Carrier        string    `gorm:"column:carrier"`
	Providers      textArray `gorm:"column:providers;type:text[]"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (shippingMethodMappingModel) TableName() string { return "shipping_method_mappings" }

func (m shippingMethodMappingModel) toDomain() shippingDomain.MethodMapping {
	return shippingDomain.MethodMapping{
		ID: m.ID, TenantID: m.TenantID, ShippingMethod: m.ShippingMethod, Carrier: shippingDomain.CarrierKey(m.Carrier),
		Providers: []string(nonNil(m.Providers)), CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// MethodMappingRepo persists which carrier and providers each shop
// shipping method uses.
type MethodMappingRepo struct{ db *gorm.DB }

var _ shippingDomain.MethodMappingRepository = (*MethodMappingRepo)(nil)

func NewMethodMappingRepo(db *gorm.DB) *MethodMappingRepo { return &MethodMappingRepo{db: db} }

func mappingMethodConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return shippingDomain.ErrMappingMethodTaken
	}
	return err
}

func (r *MethodMappingRepo) List(ctx context.Context) ([]shippingDomain.MethodMapping, error) {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return nil, err
	}
	var ms []shippingMethodMappingModel
	if err := tx.Order("shipping_method, id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("methodMappingRepo.List: %w", err)
	}
	out := make([]shippingDomain.MethodMapping, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toDomain())
	}
	return out, nil
}

func (r *MethodMappingRepo) Get(ctx context.Context, id string) (*shippingDomain.MethodMapping, error) {
	return r.first(ctx, "methodMappingRepo.Get", "id = ?", id, shippingDomain.ErrMappingNotFound)
}

func (r *MethodMappingRepo) FindByMethod(ctx context.Context, shippingMethod string) (*shippingDomain.MethodMapping, error) {
	return r.first(ctx, "methodMappingRepo.FindByMethod", "shipping_method = ?", shippingMethod, nil)
}

// first loads one mapping matching where; notFound is returned when there
// is none (nil: nil, nil).
func (r *MethodMappingRepo) first(ctx context.Context, op, where string, arg any, notFound error) (*shippingDomain.MethodMapping, error) {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return nil, err
	}
	var m shippingMethodMappingModel
	err = tx.Where(where, arg).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	out := m.toDomain()
	return &out, nil
}

func (r *MethodMappingRepo) Create(ctx context.Context, mm *shippingDomain.MethodMapping) error {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return err
	}
	m := shippingMethodMappingModel{
		TenantID: mm.TenantID, ShippingMethod: mm.ShippingMethod, Carrier: string(mm.Carrier),
		Providers: nonNil(mm.Providers), CreatedAt: mm.CreatedAt, UpdatedAt: mm.UpdatedAt,
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("methodMappingRepo.Create: %w", mappingMethodConflict(err))
	}
	mm.ID = m.ID
	return nil
}

func (r *MethodMappingRepo) Update(ctx context.Context, mm *shippingDomain.MethodMapping) error {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return err
	}
	res := tx.Model(&shippingMethodMappingModel{}).Where("id = ?", mm.ID).Updates(map[string]any{
		"shipping_method": mm.ShippingMethod, "carrier": string(mm.Carrier), "providers": nonNil(mm.Providers), "updated_at": mm.UpdatedAt,
	})
	if res.Error != nil {
		return fmt.Errorf("methodMappingRepo.Update: %w", mappingMethodConflict(res.Error))
	}
	if res.RowsAffected == 0 {
		return shippingDomain.ErrMappingNotFound
	}
	return nil
}

func (r *MethodMappingRepo) Delete(ctx context.Context, id string) error {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&shippingMethodMappingModel{})
	if res.Error != nil {
		return fmt.Errorf("methodMappingRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return shippingDomain.ErrMappingNotFound
	}
	return nil
}

func (r *MethodMappingRepo) CountByCarrier(ctx context.Context, carrier shippingDomain.CarrierKey) (int64, error) {
	tx, err := shippingTx(ctx, "methodMappingRepo")
	if err != nil {
		return 0, err
	}
	var n int64
	if err := tx.Model(&shippingMethodMappingModel{}).Where("carrier = ?", string(carrier)).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("methodMappingRepo.CountByCarrier: %w", err)
	}
	return n, nil
}
