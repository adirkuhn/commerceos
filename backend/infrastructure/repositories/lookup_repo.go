package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// LookupRepo keeps a shop's lookup settings and its VAT number checks, in
// the caller's tenant transaction.
type LookupRepo struct{}

func NewLookupRepo() *LookupRepo { return &LookupRepo{} }

var (
	_ lookups.SettingsRepository = (*LookupRepo)(nil)
	_ lookups.VATCheckRepository = (*LookupRepo)(nil)
)

func (r *LookupRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("lookupRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type lookupSettingsModel struct {
	TenantID        string     `gorm:"primaryKey"`
	VIESEnabled     bool       `gorm:"column:vies_enabled"`
	KVKEnabled      bool       `gorm:"column:kvk_enabled"`
	KVKEnvironment  string     `gorm:"column:kvk_environment"`
	KVKKeyEncrypted string     `gorm:"column:kvk_key_encrypted"`
	KVKKeySetAt     *time.Time `gorm:"column:kvk_key_set_at"`
	KVKWebsite      bool       `gorm:"column:kvk_website_enabled"`
	UpdatedAt       time.Time
}

func (lookupSettingsModel) TableName() string { return "lookup_settings" }

// GetSettings returns the shop's lookup settings; both off when it never
// saved any.
func (r *LookupRepo) GetSettings(ctx context.Context) (*lookups.Settings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	id := tenant.IDFromContext(ctx)
	var rows []lookupSettingsModel
	if err := tx.Where("tenant_id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lookupRepo settings: %w", err)
	}
	if len(rows) == 0 {
		return lookups.DefaultSettings(id), nil
	}
	m := rows[0]
	return &lookups.Settings{
		TenantID: m.TenantID, VIESEnabled: m.VIESEnabled, KVKEnabled: m.KVKEnabled,
		KVKEnvironment: lookups.KVKEnvironment(m.KVKEnvironment), KVKKeyEncrypted: m.KVKKeyEncrypted,
		KVKKeySetAt: utcPtr(m.KVKKeySetAt), KVKWebsiteEnabled: m.KVKWebsite, UpdatedAt: m.UpdatedAt.UTC(),
	}, nil
}

// SaveSettings writes the shop's lookup settings.
func (r *LookupRepo) SaveSettings(ctx context.Context, s *lookups.Settings) error {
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
	m := lookupSettingsModel{
		TenantID: s.TenantID, VIESEnabled: s.VIESEnabled, KVKEnabled: s.KVKEnabled,
		KVKEnvironment: string(s.KVKEnvironment), KVKKeyEncrypted: s.KVKKeyEncrypted,
		KVKKeySetAt: utcPtr(s.KVKKeySetAt), KVKWebsite: s.KVKWebsiteEnabled, UpdatedAt: s.UpdatedAt.UTC(),
	}
	if err := tx.Save(&m).Error; err != nil {
		return fmt.Errorf("lookupRepo save settings: %w", err)
	}
	return nil
}

type vatCheckModel struct {
	TenantID          string `gorm:"primaryKey"`
	VATNumber         string `gorm:"primaryKey;column:vat_number"`
	Valid             bool
	RegisteredName    string
	RegisteredAddress string
	CheckedAt         time.Time
}

func (vatCheckModel) TableName() string { return "vat_checks" }

func (m vatCheckModel) toDomain() lookups.VATCheck {
	return lookups.VATCheck{
		TenantID: m.TenantID, VATNumber: m.VATNumber, Valid: m.Valid,
		Name: m.RegisteredName, Address: m.RegisteredAddress, CheckedAt: m.CheckedAt.UTC(),
	}
}

// SaveCheck replaces the number's check with c.
func (r *LookupRepo) SaveCheck(ctx context.Context, c *lookups.VATCheck) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if c.TenantID == "" {
		c.TenantID = tenant.IDFromContext(ctx)
	}
	m := vatCheckModel{
		TenantID: c.TenantID, VATNumber: c.VATNumber, Valid: c.Valid,
		RegisteredName: c.Name, RegisteredAddress: c.Address, CheckedAt: c.CheckedAt.UTC(),
	}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "vat_number"}},
		DoUpdates: clause.AssignmentColumns([]string{"valid", "registered_name", "registered_address", "checked_at"}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("lookupRepo save check: %w", err)
	}
	return nil
}

// GetCheck is the check of a number, ErrVATCheckNotFound without one.
func (r *LookupRepo) GetCheck(ctx context.Context, number string) (*lookups.VATCheck, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []vatCheckModel
	if err := tx.Where("tenant_id = ? AND vat_number = ?", tenant.IDFromContext(ctx), number).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lookupRepo check: %w", err)
	}
	if len(rows) == 0 {
		return nil, lookups.ErrVATCheckNotFound
	}
	c := rows[0].toDomain()
	return &c, nil
}

// Checks are the checks of numbers, by number.
func (r *LookupRepo) Checks(ctx context.Context, numbers []string) (map[string]lookups.VATCheck, error) {
	out := map[string]lookups.VATCheck{}
	if len(numbers) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []vatCheckModel
	if err := tx.Where("tenant_id = ? AND vat_number IN ?", tenant.IDFromContext(ctx), numbers).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lookupRepo checks: %w", err)
	}
	for _, m := range rows {
		out[m.VATNumber] = m.toDomain()
	}
	return out, nil
}
