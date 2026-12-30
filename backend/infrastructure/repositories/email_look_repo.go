package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// EmailLookRepo keeps a shop's look in the built-in emails
// (message_email_looks, #387).
type EmailLookRepo struct{}

func NewEmailLookRepo() *EmailLookRepo { return &EmailLookRepo{} }

var _ mcDomain.EmailLookRepository = (*EmailLookRepo)(nil)

type emailLookModel struct {
	TenantID  string    `gorm:"column:tenant_id;type:uuid;primaryKey"`
	Color     *string   `gorm:"column:color"`
	LogoURL   *string   `gorm:"column:logo_url"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (emailLookModel) TableName() string { return "message_email_looks" }

func emailLookTx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("emailLookRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (EmailLookRepo) Get(ctx context.Context) (mcDomain.EmailLook, error) {
	tx, err := emailLookTx(ctx)
	if err != nil {
		return mcDomain.EmailLook{}, err
	}
	var rows []emailLookModel
	if err := tx.Where("tenant_id = NULLIF(?, '')::uuid", tenant.IDFromContext(ctx)).Limit(1).Find(&rows).Error; err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("emailLookRepo.Get: %w", err)
	}
	out := mcDomain.EmailLook{TenantID: tenant.IDFromContext(ctx)}
	if len(rows) == 0 {
		return out, nil
	}
	out.Color, out.LogoURL = deref(rows[0].Color), deref(rows[0].LogoURL)
	return out, nil
}

func (EmailLookRepo) Save(ctx context.Context, l mcDomain.EmailLook) error {
	tx, err := emailLookTx(ctx)
	if err != nil {
		return err
	}
	m := emailLookModel{TenantID: tenant.IDFromContext(ctx), Color: nonEmpty(l.Color), LogoURL: nonEmpty(l.LogoURL), UpdatedAt: time.Now()}
	err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"color", "logo_url", "updated_at"})}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("emailLookRepo.Save: %w", err)
	}
	return nil
}
