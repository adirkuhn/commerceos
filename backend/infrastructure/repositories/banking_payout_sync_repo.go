package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/banking"
)

var _ banking.PayoutSyncRepository = (*BankingRepo)(nil)

type payoutSyncModel struct {
	ID            string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	TenantID      string     `gorm:"column:tenant_id"`
	AccountID     string     `gorm:"column:account_id"`
	ConnectionID  string     `gorm:"column:connection_id"`
	SyncFrom      time.Time  `gorm:"column:sync_from"`
	SyncedTo      *time.Time `gorm:"column:synced_to"`
	Behind        bool       `gorm:"column:behind"`
	PendingRunID  string     `gorm:"column:pending_run_id"`
	PendingFrom   *time.Time `gorm:"column:pending_from"`
	PendingTo     *time.Time `gorm:"column:pending_to"`
	LastSyncedAt  *time.Time `gorm:"column:last_synced_at"`
	LastErrorCode string     `gorm:"column:last_error_code"`
	Failures      int        `gorm:"column:failures"`
	NextAttemptAt *time.Time `gorm:"column:next_attempt_at"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
}

func (payoutSyncModel) TableName() string { return "provider_payout_syncs" }

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func payoutSyncToModel(s banking.PayoutSync) payoutSyncModel {
	return payoutSyncModel{ID: s.ID, TenantID: s.TenantID, AccountID: s.AccountID, ConnectionID: s.ConnectionID, SyncFrom: s.SyncFrom,
		SyncedTo: s.SyncedTo, Behind: s.Behind, PendingRunID: s.PendingRunID, PendingFrom: optTime(s.PendingFrom), PendingTo: optTime(s.PendingTo),
		LastSyncedAt: s.LastSyncedAt, LastErrorCode: s.LastErrorCode, Failures: s.Failures, NextAttemptAt: s.NextAttemptAt,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}
}

func (m payoutSyncModel) domain() banking.PayoutSync {
	s := banking.PayoutSync{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, ConnectionID: m.ConnectionID, SyncFrom: m.SyncFrom.UTC(),
		SyncedTo: m.SyncedTo, Behind: m.Behind, PendingRunID: m.PendingRunID, LastSyncedAt: m.LastSyncedAt, LastErrorCode: m.LastErrorCode,
		Failures: m.Failures, NextAttemptAt: m.NextAttemptAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	if m.PendingFrom != nil {
		s.PendingFrom = m.PendingFrom.UTC()
	}
	if m.PendingTo != nil {
		s.PendingTo = m.PendingTo.UTC()
	}
	return s
}

func (r *BankingRepo) GetPayoutSync(ctx context.Context, accountID string) (*banking.PayoutSync, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m payoutSyncModel
	if err := tx.Where("account_id = ?", accountID).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrPayoutSyncNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetPayoutSync: %w", err)
	}
	s := m.domain()
	return &s, nil
}

// SavePayoutSync inserts the account's sync or updates it.
func (r *BankingRepo) SavePayoutSync(ctx context.Context, s *banking.PayoutSync) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	m := payoutSyncToModel(*s)
	q := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "account_id"}}, DoUpdates: clause.AssignmentColumns([]string{
		"connection_id", "sync_from", "synced_to", "behind", "pending_run_id", "pending_from", "pending_to", "last_synced_at",
		"last_error_code", "failures", "next_attempt_at", "updated_at"})})
	if m.ID == "" {
		q = q.Omit("id")
	}
	if err := q.Create(&m).Error; err != nil {
		return fmt.Errorf("bankingRepo.SavePayoutSync: %w", err)
	}
	if m.ID != "" {
		s.ID = m.ID
	}
	return nil
}

func (r *BankingRepo) DeletePayoutSync(ctx context.Context, accountID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("account_id = ?", accountID).Delete(&payoutSyncModel{})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.DeletePayoutSync: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrPayoutSyncNotFound
	}
	return nil
}

// ListPayoutSyncs lists the syncs the transaction sees: every shop's
// under bypass_rls (the job), else the shop's own.
func (r *BankingRepo) ListPayoutSyncs(ctx context.Context) ([]banking.PayoutSync, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []payoutSyncModel
	if err := tx.Order("created_at, id").Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ListPayoutSyncs: %w", err)
	}
	out := make([]banking.PayoutSync, len(ms))
	for i, m := range ms {
		out[i] = m.domain()
	}
	return out, nil
}
