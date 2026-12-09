package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	fxDomain "github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type exchangeRateModel struct {
	ID           string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID     string    `gorm:"not null;type:uuid"`
	RateDate     time.Time `gorm:"type:date"`
	BaseCurrency string
	CurrencyCode string
	RateMicros   int64
	Source       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (exchangeRateModel) TableName() string { return "exchange_rates_daily" }

// ExchangeRateRepo keeps a shop's exchange rates by day, in the caller's
// tenant transaction.
type ExchangeRateRepo struct{ db *gorm.DB }

func NewExchangeRateRepo(db *gorm.DB) *ExchangeRateRepo { return &ExchangeRateRepo{db: db} }

var _ fxDomain.CurrentRates = (*ExchangeRateRepo)(nil)

func (r *ExchangeRateRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("fx: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

// preferManual orders a day's rates with the hand-typed one first.
const preferManual = "rate_date DESC, (source = 'manual') DESC"

// FindByCurrency is today's (UTC) rate against the shop's current currency.
func (r *ExchangeRateRepo) FindByCurrency(ctx context.Context, currencyCode string) (*fxDomain.ExchangeRate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []exchangeRateModel
	err = tx.Table("exchange_rates_daily AS r").Select("r.*").
		Joins("JOIN tenant_settings s ON s.tenant_id = r.tenant_id AND s.default_currency = r.base_currency").
		Where("r.tenant_id = ? AND r.currency_code = ? AND r.rate_date <= (now() AT TIME ZONE 'UTC')::date", tenant.IDFromContext(ctx), currencyCode).
		Order("r.rate_date DESC, (r.source = 'manual') DESC").Limit(1).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.FindByCurrency: %w", err)
	}
	return firstRate(rows), nil
}

func (r *ExchangeRateRepo) RateOn(ctx context.Context, base, currency string, date time.Time) (*fxDomain.ExchangeRate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []exchangeRateModel
	err = tx.Where("tenant_id = ? AND base_currency = ? AND currency_code = ? AND rate_date <= ?",
		tenant.IDFromContext(ctx), base, currency, fxDomain.Day(date)).
		Order(preferManual).Limit(1).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.RateOn: %w", err)
	}
	return firstRate(rows), nil
}

func (r *ExchangeRateRepo) Current(ctx context.Context, base string, date time.Time) ([]fxDomain.ExchangeRate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []exchangeRateModel
	err = tx.Raw(`SELECT DISTINCT ON (currency_code) * FROM exchange_rates_daily
		WHERE tenant_id = ? AND base_currency = ? AND rate_date <= ?
		ORDER BY currency_code, `+preferManual, tenant.IDFromContext(ctx), base, fxDomain.Day(date)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.Current: %w", err)
	}
	return toRates(rows), nil
}

func (r *ExchangeRateRepo) List(ctx context.Context, base string, f fxDomain.ListFilter) ([]fxDomain.ExchangeRate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Where("tenant_id = ? AND base_currency = ?", tenant.IDFromContext(ctx), base)
	if f.CurrencyCode != "" {
		q = q.Where("currency_code = ?", f.CurrencyCode)
	}
	if f.From != nil {
		q = q.Where("rate_date >= ?", fxDomain.Day(*f.From))
	}
	if f.To != nil {
		q = q.Where("rate_date <= ?", fxDomain.Day(*f.To))
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	var rows []exchangeRateModel
	if err := q.Order(preferManual + ", currency_code").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.List: %w", err)
	}
	return toRates(rows), nil
}

func (r *ExchangeRateRepo) Find(ctx context.Context, base, currency string, date time.Time, source fxDomain.Source) (*fxDomain.ExchangeRate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []exchangeRateModel
	err = tx.Where("tenant_id = ? AND base_currency = ? AND currency_code = ? AND rate_date = ? AND source = ?",
		tenant.IDFromContext(ctx), base, currency, fxDomain.Day(date), string(source)).Limit(1).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.Find: %w", err)
	}
	return firstRate(rows), nil
}

var rateConflict = clause.OnConflict{
	Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "base_currency"}, {Name: "currency_code"}, {Name: "rate_date"}, {Name: "source"}},
	DoUpdates: clause.AssignmentColumns([]string{"rate_micros", "updated_at"}),
}

func (r *ExchangeRateRepo) Save(ctx context.Context, rate *fxDomain.ExchangeRate) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toRateModel(ctx, *rate)
	if err := tx.Clauses(rateConflict, clause.Returning{Columns: []clause.Column{{Name: "id"}, {Name: "created_at"}}}).Create(&m).Error; err != nil {
		return fmt.Errorf("exchangeRateRepo.Save: %w", err)
	}
	rate.ID, rate.TenantID, rate.CreatedAt, rate.UpdatedAt = m.ID, m.TenantID, m.CreatedAt.UTC(), m.UpdatedAt.UTC()
	return nil
}

func (r *ExchangeRateRepo) SaveMany(ctx context.Context, rates []fxDomain.ExchangeRate) error {
	if len(rates) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	ms := make([]exchangeRateModel, len(rates))
	for i, rate := range rates {
		ms[i] = toRateModel(ctx, rate)
	}
	if err := tx.Clauses(rateConflict).CreateInBatches(&ms, 500).Error; err != nil {
		return fmt.Errorf("exchangeRateRepo.SaveMany: %w", err)
	}
	return nil
}

func (r *ExchangeRateRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("id = ?", id).Delete(&exchangeRateModel{}).Error; err != nil {
		return fmt.Errorf("exchangeRateRepo.Delete: %w", err)
	}
	return nil
}

func (r *ExchangeRateRepo) LatestDate(ctx context.Context, base string, source fxDomain.Source) (*time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var latest sql.NullTime
	err = tx.Raw(`SELECT MAX(rate_date) FROM exchange_rates_daily WHERE tenant_id = ? AND base_currency = ? AND source = ?`,
		tenant.IDFromContext(ctx), base, string(source)).Row().Scan(&latest)
	if err != nil {
		return nil, fmt.Errorf("exchangeRateRepo.LatestDate: %w", err)
	}
	if !latest.Valid {
		return nil, nil
	}
	d := fxDomain.Day(latest.Time)
	return &d, nil
}

func toRateModel(ctx context.Context, r fxDomain.ExchangeRate) exchangeRateModel {
	now := time.Now().UTC()
	tid := r.TenantID
	if tid == "" {
		tid = tenant.IDFromContext(ctx)
	}
	return exchangeRateModel{
		TenantID: tid, RateDate: fxDomain.Day(r.RateDate), BaseCurrency: r.BaseCurrency, CurrencyCode: r.CurrencyCode,
		RateMicros: r.RateMicros, Source: string(r.Source), CreatedAt: now, UpdatedAt: now,
	}
}

func firstRate(rows []exchangeRateModel) *fxDomain.ExchangeRate {
	if len(rows) == 0 {
		return nil
	}
	r := toExchangeRateDomain(rows[0])
	return &r
}

func toRates(rows []exchangeRateModel) []fxDomain.ExchangeRate {
	out := make([]fxDomain.ExchangeRate, len(rows))
	for i, m := range rows {
		out[i] = toExchangeRateDomain(m)
	}
	return out
}

func toExchangeRateDomain(m exchangeRateModel) fxDomain.ExchangeRate {
	return fxDomain.ExchangeRate{
		ID: m.ID, TenantID: m.TenantID, RateDate: fxDomain.Day(m.RateDate), BaseCurrency: m.BaseCurrency,
		CurrencyCode: m.CurrencyCode, RateMicros: m.RateMicros, Source: fxDomain.Source(m.Source),
		CreatedAt: m.CreatedAt.UTC(), UpdatedAt: m.UpdatedAt.UTC(),
	}
}

// FXSettingsRepo keeps a shop's exchange-rate set-up.
type FXSettingsRepo struct{}

func NewFXSettingsRepo() *FXSettingsRepo { return &FXSettingsRepo{} }

var _ fxDomain.SettingsRepository = (*FXSettingsRepo)(nil)

type fxSettingsModel struct {
	TenantID   string `gorm:"primaryKey"`
	ECBEnabled bool   `gorm:"column:ecb_enabled"`
	UpdatedAt  time.Time
}

func (fxSettingsModel) TableName() string { return "fx_settings" }

func (r *FXSettingsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("fxSettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *FXSettingsRepo) GetSettings(ctx context.Context) (*fxDomain.Settings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	id := tenant.IDFromContext(ctx)
	var rows []fxSettingsModel
	if err := tx.Where("tenant_id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("fxSettingsRepo.GetSettings: %w", err)
	}
	if len(rows) == 0 {
		return &fxDomain.Settings{TenantID: id}, nil
	}
	return &fxDomain.Settings{TenantID: rows[0].TenantID, ECBEnabled: rows[0].ECBEnabled, UpdatedAt: rows[0].UpdatedAt.UTC()}, nil
}

func (r *FXSettingsRepo) SaveSettings(ctx context.Context, s *fxDomain.Settings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if s.TenantID == "" {
		s.TenantID = tenant.IDFromContext(ctx)
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = time.Now().UTC()
	}
	m := fxSettingsModel{TenantID: s.TenantID, ECBEnabled: s.ECBEnabled, UpdatedAt: s.UpdatedAt}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"ecb_enabled", "updated_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("fxSettingsRepo.SaveSettings: %w", err)
	}
	return nil
}

func (r *FXSettingsRepo) ECBShops(ctx context.Context) ([]fxDomain.ECBShop, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		TenantID     string
		BaseCurrency string
	}
	err = tx.Raw(`SELECT f.tenant_id, s.default_currency AS base_currency
		FROM fx_settings f JOIN tenant_settings s ON s.tenant_id = f.tenant_id
		WHERE f.ecb_enabled ORDER BY f.tenant_id`).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("fxSettingsRepo.ECBShops: %w", err)
	}
	out := make([]fxDomain.ECBShop, len(rows))
	for i, row := range rows {
		out[i] = fxDomain.ECBShop{TenantID: row.TenantID, BaseCurrency: row.BaseCurrency}
	}
	return out, nil
}
