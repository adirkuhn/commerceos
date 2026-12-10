package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type courierModel struct {
	ID                 string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string `gorm:"type:uuid"`
	Name               string
	Kind               string
	Email              string
	Phone              string
	CurrencyCode       string
	VATRateBasisPoints int `gorm:"column:vat_rate_basis_points"`
	DefaultFixedMinor  int64
	DefaultPerKmMinor  int64 `gorm:"column:default_per_km_minor"`
	Active             bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (courierModel) TableName() string { return "couriers" }

type courierRateModel struct {
	CourierID      string `gorm:"primaryKey;type:uuid"`
	TenantID       string `gorm:"type:uuid"`
	ShippingMethod string `gorm:"primaryKey"`
	FixedMinor     int64
	PerKmMinor     int64 `gorm:"column:per_km_minor"`
}

func (courierRateModel) TableName() string { return "courier_rates" }

// CourierRepo stores couriers and their rates per shipping method.
type CourierRepo struct{ db *gorm.DB }

var _ deliveriesDomain.CourierRepository = (*CourierRepo)(nil)

func NewCourierRepo(db *gorm.DB) *CourierRepo { return &CourierRepo{db: db} }

func deliveriesTx(ctx context.Context, repo string) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, fmt.Errorf("%s: operation called outside a transaction", repo)
	}
	return tx.WithContext(ctx), nil
}

func (r *CourierRepo) List(ctx context.Context) ([]deliveriesDomain.Courier, error) {
	tx, err := deliveriesTx(ctx, "courierRepo")
	if err != nil {
		return nil, err
	}
	var ms []courierModel
	if err := tx.Order("active DESC, name, id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("courierRepo.List: %w", err)
	}
	var rates []courierRateModel
	if err := tx.Find(&rates).Error; err != nil {
		return nil, fmt.Errorf("courierRepo.List rates: %w", err)
	}
	out := make([]deliveriesDomain.Courier, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toDomain(rates))
	}
	return out, nil
}

func (r *CourierRepo) Get(ctx context.Context, id string) (*deliveriesDomain.Courier, error) {
	tx, err := deliveriesTx(ctx, "courierRepo")
	if err != nil {
		return nil, err
	}
	var m courierModel
	err = tx.Where("id = ?", id).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, deliveriesDomain.ErrCourierNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("courierRepo.Get: %w", err)
	}
	var rates []courierRateModel
	if err := tx.Where("courier_id = ?", id).Find(&rates).Error; err != nil {
		return nil, fmt.Errorf("courierRepo.Get rates: %w", err)
	}
	c := m.toDomain(rates)
	return &c, nil
}

func (r *CourierRepo) Create(ctx context.Context, c *deliveriesDomain.Courier) error {
	tx, err := deliveriesTx(ctx, "courierRepo")
	if err != nil {
		return err
	}
	m := courierModelFromDomain(c)
	m.ID = ""
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("courierRepo.Create: %w", err)
	}
	c.ID, c.CreatedAt, c.UpdatedAt = m.ID, m.CreatedAt, m.UpdatedAt
	return r.replaceRates(tx, c)
}

func (r *CourierRepo) Update(ctx context.Context, c *deliveriesDomain.Courier) error {
	tx, err := deliveriesTx(ctx, "courierRepo")
	if err != nil {
		return err
	}
	m := courierModelFromDomain(c)
	res := tx.Model(&courierModel{}).Where("id = ?", c.ID).Updates(map[string]any{
		"name": m.Name, "kind": m.Kind, "email": m.Email, "phone": m.Phone, "currency_code": m.CurrencyCode,
		"vat_rate_basis_points": m.VATRateBasisPoints, "default_fixed_minor": m.DefaultFixedMinor,
		"default_per_km_minor": m.DefaultPerKmMinor, "active": m.Active, "updated_at": c.UpdatedAt,
	})
	if res.Error != nil {
		return fmt.Errorf("courierRepo.Update: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return deliveriesDomain.ErrCourierNotFound
	}
	return r.replaceRates(tx, c)
}

func (r *CourierRepo) Delete(ctx context.Context, id string) error {
	tx, err := deliveriesTx(ctx, "courierRepo")
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&courierModel{})
	if res.Error != nil {
		return fmt.Errorf("courierRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return deliveriesDomain.ErrCourierNotFound
	}
	return nil
}

func (r *CourierRepo) replaceRates(tx *gorm.DB, c *deliveriesDomain.Courier) error {
	if err := tx.Where("courier_id = ?", c.ID).Delete(&courierRateModel{}).Error; err != nil {
		return fmt.Errorf("courierRepo rates: %w", err)
	}
	if len(c.MethodRates) == 0 {
		return nil
	}
	rows := make([]courierRateModel, 0, len(c.MethodRates))
	for method, rate := range c.MethodRates {
		rows = append(rows, courierRateModel{CourierID: c.ID, TenantID: c.TenantID, ShippingMethod: method, FixedMinor: rate.FixedMinor, PerKmMinor: rate.PerKmMinor})
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("courierRepo rates: %w", err)
	}
	return nil
}

func courierModelFromDomain(c *deliveriesDomain.Courier) courierModel {
	return courierModel{
		ID: c.ID, TenantID: c.TenantID, Name: c.Name, Kind: string(c.Kind), Email: c.Email, Phone: c.Phone,
		CurrencyCode: c.CurrencyCode, VATRateBasisPoints: c.VATRateBasisPoints,
		DefaultFixedMinor: c.DefaultRate.FixedMinor, DefaultPerKmMinor: c.DefaultRate.PerKmMinor,
		Active: c.Active, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func (m courierModel) toDomain(rates []courierRateModel) deliveriesDomain.Courier {
	methodRates := map[string]deliveriesDomain.Rate{}
	for _, r := range rates {
		if r.CourierID == m.ID {
			methodRates[r.ShippingMethod] = deliveriesDomain.Rate{FixedMinor: r.FixedMinor, PerKmMinor: r.PerKmMinor}
		}
	}
	return deliveriesDomain.Courier{
		ID: m.ID, TenantID: m.TenantID, Name: m.Name, Kind: deliveriesDomain.CourierKind(m.Kind), Email: m.Email, Phone: m.Phone,
		CurrencyCode: m.CurrencyCode, VATRateBasisPoints: m.VATRateBasisPoints,
		DefaultRate: deliveriesDomain.Rate{FixedMinor: m.DefaultFixedMinor, PerKmMinor: m.DefaultPerKmMinor},
		MethodRates: methodRates, Active: m.Active, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
