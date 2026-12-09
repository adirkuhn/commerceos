package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type incomingMailboxModel struct {
	TenantID          string `gorm:"primaryKey;type:uuid"`
	Enabled           bool
	Host              string
	Port              int
	Security          string
	Username          string
	PasswordEncrypted string
	Folder            string
	ProcessedFolder   string
	Failures          int
	NextAttemptAt     *time.Time
	LastCheckedAt     *time.Time
	LastErrorCode     string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (incomingMailboxModel) TableName() string { return "incoming_mailboxes" }

// IncomingMailboxRepo stores emailin.Mailbox; RLS scopes it to the tenant
// in ctx (all tenants for ListDue under a super-admin context).
type IncomingMailboxRepo struct{ db *gorm.DB }

func NewIncomingMailboxRepo(db *gorm.DB) *IncomingMailboxRepo { return &IncomingMailboxRepo{db: db} }

var _ emailin.Repository = (*IncomingMailboxRepo)(nil)

func (r *IncomingMailboxRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomingMailboxRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *IncomingMailboxRepo) Get(ctx context.Context) (*emailin.Mailbox, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []incomingMailboxModel
	if err := tx.Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingMailboxRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, emailin.ErrNotFound
	}
	m := mailboxFromModel(rows[0])
	return &m, nil
}

func (r *IncomingMailboxRepo) Save(ctx context.Context, m *emailin.Mailbox) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	row := mailboxToModel(*m)
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}}, UpdateAll: true}).Create(&row).Error; err != nil {
		return fmt.Errorf("incomingMailboxRepo.Save: %w", err)
	}
	return nil
}

func (r *IncomingMailboxRepo) Delete(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("TRUE").Delete(&incomingMailboxModel{})
	if res.Error != nil {
		return fmt.Errorf("incomingMailboxRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return emailin.ErrNotFound
	}
	return nil
}

func (r *IncomingMailboxRepo) SaveState(ctx context.Context, m emailin.Mailbox) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	err = tx.Model(&incomingMailboxModel{}).Where("tenant_id = ?", m.TenantID).Updates(map[string]any{
		"failures": m.Failures, "next_attempt_at": m.NextAttemptAt, "last_checked_at": m.LastCheckedAt, "last_error_code": m.LastErrorCode,
	}).Error
	if err != nil {
		return fmt.Errorf("incomingMailboxRepo.SaveState: %w", err)
	}
	return nil
}

func (r *IncomingMailboxRepo) ListDue(ctx context.Context, now time.Time) ([]emailin.Mailbox, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []incomingMailboxModel
	if err := tx.Where("enabled AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", now).
		Order("tenant_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingMailboxRepo.ListDue: %w", err)
	}
	out := make([]emailin.Mailbox, len(rows))
	for i, m := range rows {
		out[i] = mailboxFromModel(m)
	}
	return out, nil
}

func mailboxToModel(m emailin.Mailbox) incomingMailboxModel {
	return incomingMailboxModel{
		TenantID: m.TenantID, Enabled: m.Enabled, Host: m.Host, Port: m.Port, Security: string(m.Security),
		Username: m.Username, PasswordEncrypted: m.PasswordEncrypted, Folder: m.Folder, ProcessedFolder: m.ProcessedFolder,
		Failures: m.Failures, NextAttemptAt: m.NextAttemptAt, LastCheckedAt: m.LastCheckedAt, LastErrorCode: m.LastErrorCode,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func mailboxFromModel(m incomingMailboxModel) emailin.Mailbox {
	return emailin.Mailbox{
		TenantID: m.TenantID, Enabled: m.Enabled, Host: m.Host, Port: m.Port, Security: emailin.Security(m.Security),
		Username: m.Username, PasswordEncrypted: m.PasswordEncrypted, Folder: m.Folder, ProcessedFolder: m.ProcessedFolder,
		Failures: m.Failures, NextAttemptAt: utcPtr(m.NextAttemptAt), LastCheckedAt: utcPtr(m.LastCheckedAt),
		LastErrorCode: m.LastErrorCode, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
