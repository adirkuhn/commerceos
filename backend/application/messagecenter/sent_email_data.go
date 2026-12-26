package messagecenter

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// validChannel: no channel (no filter) or one messages are sent on.
func validChannel(ch messaging.Channel) bool {
	return ch == "" || ch == messaging.ChannelEmail || ch == messaging.ChannelWhatsApp
}

// ExportSentEmailsUseCase is a customer's part of a personal data
// export: every message to them, with its content, oldest first.
type ExportSentEmailsUseCase struct {
	db   *gorm.DB
	repo mcDomain.SentEmailRepository
}

func NewExportSentEmailsUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository) *ExportSentEmailsUseCase {
	return &ExportSentEmailsUseCase{db: db, repo: repo}
}

func (uc *ExportSentEmailsUseCase) Execute(ctx context.Context, customerID string) ([]mcDomain.SentEmail, error) {
	if strings.TrimSpace(customerID) == "" {
		return nil, fmt.Errorf("exportSentEmails: %w", mcDomain.ErrSentEmailCustomer)
	}
	var out []mcDomain.SentEmail
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.Export(ctx, customerID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("exportSentEmails: %w", err)
	}
	return out, nil
}

// EraseSentEmailsUseCase is a customer's part of erasing their personal
// data: their saved messages go. Document emails (invoice, quote, order)
// stay with their document, which the shop keeps for its books.
type EraseSentEmailsUseCase struct {
	db     *gorm.DB
	repo   mcDomain.SentEmailRepository
	outbox eventrecord.Enqueuer
}

func NewEraseSentEmailsUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository, outbox eventrecord.Enqueuer) *EraseSentEmailsUseCase {
	return &EraseSentEmailsUseCase{db: db, repo: repo, outbox: outbox}
}

// Execute erases and returns how many messages went.
func (uc *EraseSentEmailsUseCase) Execute(ctx context.Context, customerID string) (int, error) {
	if strings.TrimSpace(customerID) == "" {
		return 0, fmt.Errorf("eraseSentEmails: %w", mcDomain.ErrSentEmailCustomer)
	}
	var n int
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if n, err = uc.repo.DeleteForCustomer(ctx, customerID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CustomerSentEmailsErased, customerID, eventrecord.Data{"deleted": n})
	})
	if err != nil {
		return 0, fmt.Errorf("eraseSentEmails: %w", err)
	}
	return n, nil
}

// GetSentEmailSettingsUseCase is how long the shop keeps its messages.
type GetSentEmailSettingsUseCase struct {
	db   *gorm.DB
	repo mcDomain.SentEmailSettingsRepository
}

func NewGetSentEmailSettingsUseCase(db *gorm.DB, repo mcDomain.SentEmailSettingsRepository) *GetSentEmailSettingsUseCase {
	return &GetSentEmailSettingsUseCase{db: db, repo: repo}
}

func (uc *GetSentEmailSettingsUseCase) Execute(ctx context.Context) (mcDomain.SentEmailSettings, error) {
	var out mcDomain.SentEmailSettings
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.Get(ctx)
		return err
	})
	if err != nil {
		return mcDomain.SentEmailSettings{}, fmt.Errorf("getSentEmailSettings: %w", err)
	}
	return out, nil
}

// UpdateSentEmailSettingsUseCase sets how long the shop keeps its
// messages.
type UpdateSentEmailSettingsUseCase struct {
	db     *gorm.DB
	repo   mcDomain.SentEmailSettingsRepository
	outbox eventrecord.Enqueuer
}

func NewUpdateSentEmailSettingsUseCase(db *gorm.DB, repo mcDomain.SentEmailSettingsRepository, outbox eventrecord.Enqueuer) *UpdateSentEmailSettingsUseCase {
	return &UpdateSentEmailSettingsUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *UpdateSentEmailSettingsUseCase) Execute(ctx context.Context, in mcDomain.SentEmailSettings) (mcDomain.SentEmailSettings, error) {
	if err := in.Validate(); err != nil {
		return mcDomain.SentEmailSettings{}, fmt.Errorf("updateSentEmailSettings: %w", err)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		in.TenantID = tenant.IDFromContext(ctx)
		if err := uc.repo.Save(ctx, in); err != nil {
			return err
		}
		changes := eventrecord.NewChanges().Set("keep_days", before.KeepDays, in.KeepDays)
		if len(changes.Fields()) == 0 {
			return nil
		}
		return eventrecord.Record(ctx, uc.outbox, events.SentEmailSettingsUpdated, in.TenantID, changes)
	})
	if err != nil {
		return mcDomain.SentEmailSettings{}, fmt.Errorf("updateSentEmailSettings: %w", err)
	}
	return in, nil
}

// PurgeSentEmailsUseCase is the purge_sent_messages job: for every shop
// that keeps its messages a limited time, the saved messages older than
// that go. Document emails stay with their document.
type PurgeSentEmailsUseCase struct {
	db       *gorm.DB
	repo     mcDomain.SentEmailRepository
	settings mcDomain.SentEmailSettingsRepository
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewPurgeSentEmailsUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository, settings mcDomain.SentEmailSettingsRepository, outbox eventrecord.Enqueuer, now func() time.Time) *PurgeSentEmailsUseCase {
	return &PurgeSentEmailsUseCase{db: db, repo: repo, settings: settings, outbox: outbox, now: now}
}

// Run purges each shop in its own transaction; a shop that fails is
// logged and the others still run. The first failure is returned.
func (uc *PurgeSentEmailsUseCase) Run(ctx context.Context) error {
	var shops []mcDomain.SentEmailSettings
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), uc.db, func(ctx context.Context) error {
		var err error
		shops, err = uc.settings.WithKeepDays(ctx)
		return err
	})
	if err != nil {
		return fmt.Errorf("purgeSentEmails: %w", err)
	}
	now := uc.now()
	var first error
	for _, s := range shops {
		if err := uc.purge(tenant.AsTenant(ctx, s.TenantID), s, now); err != nil {
			log.Printf("purgeSentEmails: tenant %s: %v", s.TenantID, err)
			if first == nil {
				first = fmt.Errorf("purgeSentEmails: tenant %s: %w", s.TenantID, err)
			}
		}
	}
	return first
}

func (uc *PurgeSentEmailsUseCase) purge(ctx context.Context, s mcDomain.SentEmailSettings, now time.Time) error {
	cutoff, ok := s.Cutoff(now)
	if !ok {
		return nil
	}
	return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		n, err := uc.repo.DeleteBefore(ctx, cutoff)
		if err != nil || n == 0 {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.SentEmailHistoryPurged, s.TenantID, eventrecord.Data{"deleted": n, "keep_days": *s.KeepDays})
	})
}
