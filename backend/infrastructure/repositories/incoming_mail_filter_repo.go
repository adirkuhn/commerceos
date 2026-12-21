package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type incomingIgnoredSenderModel struct {
	ID        string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID  string `gorm:"type:uuid"`
	Sender    string
	CreatedAt time.Time
}

func (incomingIgnoredSenderModel) TableName() string { return "incoming_ignored_senders" }

type incomingSkippedEmailModel struct {
	TenantID   string `gorm:"primaryKey;type:uuid"`
	MessageKey string `gorm:"primaryKey"`
	Sender     string
	Subject    string
	ReceivedAt *time.Time
	Reason     string
	CreatedAt  time.Time
}

func (incomingSkippedEmailModel) TableName() string { return "incoming_skipped_emails" }

// IncomingMailFilterRepo keeps what decides which mails of the shop's
// mailbox become documents: the ignore list, the suppliers' addresses and
// the mails skipped. RLS scopes it to the tenant in ctx.
type IncomingMailFilterRepo struct{ db *gorm.DB }

func NewIncomingMailFilterRepo(db *gorm.DB) *IncomingMailFilterRepo {
	return &IncomingMailFilterRepo{db: db}
}

var (
	_ emailin.SenderRepository  = (*IncomingMailFilterRepo)(nil)
	_ emailin.SkippedRepository = (*IncomingMailFilterRepo)(nil)
)

func (r *IncomingMailFilterRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomingMailFilterRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *IncomingMailFilterRepo) ListIgnored(ctx context.Context) ([]emailin.IgnoredSender, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []incomingIgnoredSenderModel
	if err := tx.Order("created_at, sender").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingMailFilterRepo.ListIgnored: %w", err)
	}
	out := make([]emailin.IgnoredSender, len(rows))
	for i, m := range rows {
		out[i] = emailin.IgnoredSender{ID: m.ID, TenantID: m.TenantID, Sender: m.Sender, CreatedAt: m.CreatedAt.UTC()}
	}
	return out, nil
}

func (r *IncomingMailFilterRepo) AddIgnored(ctx context.Context, s *emailin.IgnoredSender) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingIgnoredSenderModel{TenantID: s.TenantID, Sender: s.Sender, CreatedAt: s.CreatedAt}
	res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "sender"}}, DoNothing: true}).Create(&m)
	if res.Error != nil {
		return fmt.Errorf("incomingMailFilterRepo.AddIgnored: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		if err := tx.Where("tenant_id = ? AND sender = ?", s.TenantID, s.Sender).Take(&m).Error; err != nil {
			return fmt.Errorf("incomingMailFilterRepo.AddIgnored: %w", err)
		}
	}
	s.ID, s.CreatedAt = m.ID, m.CreatedAt.UTC()
	return nil
}

func (r *IncomingMailFilterRepo) DeleteIgnored(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return emailin.ErrSenderNotFound
	}
	res := tx.Where("id = ?", id).Delete(&incomingIgnoredSenderModel{})
	if res.Error != nil {
		return fmt.Errorf("incomingMailFilterRepo.DeleteIgnored: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return emailin.ErrSenderNotFound
	}
	return nil
}

// KnownSupplier looks the address's domain up among the suppliers' email
// addresses and the mails that brought a document a supplier was set on;
// both by mail_domain() indexes (migrations 20261221235100, 20261221235200).
func (r *IncomingMailFilterRepo) KnownSupplier(ctx context.Context, address string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	domain := emailin.DomainOf(address)
	if domain == "" {
		return false, nil
	}
	tenantID := tenant.IDFromContext(ctx)
	var known bool
	err = tx.Raw(`SELECT EXISTS (
	        SELECT 1 FROM suppliers
	        WHERE tenant_id = ? AND email <> '' AND mail_domain(email) = ?)
	    OR EXISTS (
	        SELECT 1 FROM incoming_emails e
	        JOIN incoming_documents d ON d.email_id = e.id AND d.tenant_id = e.tenant_id
	        WHERE e.tenant_id = ? AND mail_domain(e.sender) = ? AND d.supplier_id IS NOT NULL)`,
		tenantID, domain, tenantID, domain).Scan(&known).Error
	if err != nil {
		return false, fmt.Errorf("incomingMailFilterRepo.KnownSupplier: %w", err)
	}
	return known, nil
}

func (r *IncomingMailFilterRepo) RecordSkipped(ctx context.Context, s emailin.Skipped) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingSkippedEmailModel{TenantID: tenant.IDFromContext(ctx), MessageKey: s.Key, Sender: s.From, Subject: s.Subject,
		ReceivedAt: s.ReceivedAt, Reason: string(s.Reason), CreatedAt: s.CreatedAt}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("incomingMailFilterRepo.RecordSkipped: %w", err)
	}
	return nil
}

func (r *IncomingMailFilterRepo) ListSkipped(ctx context.Context, limit int) ([]emailin.Skipped, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []incomingSkippedEmailModel
	if err := tx.Where("tenant_id = ?", tenant.IDFromContext(ctx)).Order("created_at DESC, message_key").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingMailFilterRepo.ListSkipped: %w", err)
	}
	out := make([]emailin.Skipped, len(rows))
	for i, m := range rows {
		out[i] = emailin.Skipped{Key: m.MessageKey, From: m.Sender, Subject: m.Subject, ReceivedAt: utcPtr(m.ReceivedAt),
			Reason: emailin.SkipReason(m.Reason), CreatedAt: m.CreatedAt.UTC()}
	}
	return out, nil
}

func (r *IncomingMailFilterRepo) PruneSkipped(ctx context.Context, before time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ? AND created_at < ?", tenant.IDFromContext(ctx), before).Delete(&incomingSkippedEmailModel{}).Error; err != nil {
		return fmt.Errorf("incomingMailFilterRepo.PruneSkipped: %w", err)
	}
	return nil
}
