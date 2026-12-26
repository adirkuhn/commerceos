package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// SentEmailSettingsRepo implements mcDomain.SentEmailSettingsRepository
// over sent_email_settings: one row per shop that chose; none keeps
// forever.
type SentEmailSettingsRepo struct {
	db *gorm.DB
}

func NewSentEmailSettingsRepo(db *gorm.DB) *SentEmailSettingsRepo {
	return &SentEmailSettingsRepo{db: db}
}

var _ mcDomain.SentEmailSettingsRepository = (*SentEmailSettingsRepo)(nil)

type sentEmailSettingsRow struct {
	TenantID string `gorm:"column:tenant_id"`
	KeepDays *int   `gorm:"column:keep_days"`
}

func (r *SentEmailSettingsRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("sentEmailSettingsRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SentEmailSettingsRepo) Get(ctx context.Context) (mcDomain.SentEmailSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return mcDomain.SentEmailSettings{}, err
	}
	id := tenant.IDFromContext(ctx)
	var rows []sentEmailSettingsRow
	if err := tx.Raw(`SELECT tenant_id, keep_days FROM sent_email_settings WHERE tenant_id = NULLIF(?, '')::uuid`, id).Scan(&rows).Error; err != nil {
		return mcDomain.SentEmailSettings{}, fmt.Errorf("sentEmailSettingsRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return mcDomain.SentEmailSettings{TenantID: id}, nil
	}
	return mcDomain.SentEmailSettings{TenantID: rows[0].TenantID, KeepDays: rows[0].KeepDays}, nil
}

func (r *SentEmailSettingsRepo) Save(ctx context.Context, s mcDomain.SentEmailSettings) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	err = tx.Exec(`INSERT INTO sent_email_settings (tenant_id, keep_days, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET keep_days = EXCLUDED.keep_days, updated_at = EXCLUDED.updated_at`,
		s.TenantID, s.KeepDays, time.Now()).Error
	if err != nil {
		return fmt.Errorf("sentEmailSettingsRepo.Save: %w", err)
	}
	return nil
}

func (r *SentEmailSettingsRepo) WithKeepDays(ctx context.Context) ([]mcDomain.SentEmailSettings, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []sentEmailSettingsRow
	if err := tx.Raw(`SELECT tenant_id, keep_days FROM sent_email_settings WHERE keep_days IS NOT NULL ORDER BY tenant_id`).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("sentEmailSettingsRepo.WithKeepDays: %w", err)
	}
	out := make([]mcDomain.SentEmailSettings, len(rows))
	for i, m := range rows {
		out[i] = mcDomain.SentEmailSettings{TenantID: m.TenantID, KeepDays: m.KeepDays}
	}
	return out, nil
}
