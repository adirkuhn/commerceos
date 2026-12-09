// Package senders holds the use cases for a shop's sender identities:
// the trading names its documents can go out as.
package senders

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service keeps a shop's sender identities. Its events name ids and the
// fields that changed, never the details themselves.
type Service struct {
	db     *gorm.DB
	repo   senders.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewService(db *gorm.DB, repo senders.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// List is the shop's identities by trading name, archived ones too.
func (s *Service) List(ctx context.Context) ([]senders.Identity, error) {
	var out []senders.Identity
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listSenderIdentities: %w", err)
	}
	return out, nil
}

// Get is one identity, archived or not: a document keeps printing as
// the identity it went out with.
func (s *Service) Get(ctx context.Context, id string) (*senders.Identity, error) {
	var out *senders.Identity
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getSenderIdentity: %w", err)
	}
	return out, nil
}

func (s *Service) Create(ctx context.Context, in senders.Input) (*senders.Identity, error) {
	i, err := senders.New(tenant.IDFromContext(ctx), in, s.now())
	if err != nil {
		return nil, fmt.Errorf("createSenderIdentity: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, i); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.SenderIdentityCreated, i.ID,
			eventrecord.Data{"has_logo": i.Logo != nil, "has_own_bank_account": i.IBAN != ""})
	})
	if err != nil {
		return nil, fmt.Errorf("createSenderIdentity: %w", err)
	}
	return i, nil
}

// Update replaces an identity's details; documents printing as it show
// them from then on, as they do the company profile's.
func (s *Service) Update(ctx context.Context, id string, in senders.Input) (*senders.Identity, error) {
	var i *senders.Identity
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if i, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := i.Input
		if err := i.Revise(in, s.now()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, i); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.SenderIdentityUpdated, i.ID, eventrecord.Data{"changed_fields": changed(before, i.Input)})
	})
	if err != nil {
		return nil, fmt.Errorf("updateSenderIdentity: %w", err)
	}
	return i, nil
}

// Archive puts an identity away: nothing new picks it, while documents
// and workflows that did keep it.
func (s *Service) Archive(ctx context.Context, id string) (*senders.Identity, error) {
	return s.setArchived(ctx, id, true)
}

// Restore brings an archived identity back.
func (s *Service) Restore(ctx context.Context, id string) (*senders.Identity, error) {
	return s.setArchived(ctx, id, false)
}

func (s *Service) setArchived(ctx context.Context, id string, archive bool) (*senders.Identity, error) {
	var i *senders.Identity
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if i, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		if (i.ArchivedAt != nil) == archive {
			return nil
		}
		action := events.SenderIdentityRestored
		if archive {
			i.Archive(s.now())
			action = events.SenderIdentityArchived
		} else {
			i.Restore(s.now())
		}
		if err := s.repo.Update(ctx, i); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, action, i.ID)
	})
	if err != nil {
		if archive {
			return nil, fmt.Errorf("archiveSenderIdentity: %w", err)
		}
		return nil, fmt.Errorf("restoreSenderIdentity: %w", err)
	}
	return i, nil
}

// changed names the details that differ, never their values.
func changed(before, after senders.Input) []string {
	out := []string{}
	add := func(field string, differ bool) {
		if differ {
			out = append(out, field)
		}
	}
	add("trading_name", before.TradingName != after.TradingName)
	add("legal_name", before.LegalName != after.LegalName)
	add("vat_number", before.VATNumber != after.VATNumber)
	add("chamber_of_commerce", before.ChamberOfCommerce != after.ChamberOfCommerce)
	add("address", before.Address != after.Address)
	add("email", before.Email != after.Email)
	add("reply_to", before.ReplyTo != after.ReplyTo)
	add("phone", before.Phone != after.Phone)
	add("website", before.Website != after.Website)
	add("bank_account", before.IBAN != after.IBAN || before.BIC != after.BIC || before.BankAccountName != after.BankAccountName)
	add("logo", !sameLogo(before.Logo, after.Logo))
	return out
}

func sameLogo(a, b *senders.Logo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ContentType == b.ContentType && string(a.Data) == string(b.Data)
}

// Checker says, in the caller's transaction, whether an identity may be
// picked: the shop's own and not archived. Other modules' use cases call
// it before they save a pick.
type Checker struct{ repo senders.Repository }

func NewChecker(repo senders.Repository) Checker { return Checker{repo: repo} }

// Usable is nil for an identity that may be picked; nil id (the company
// profile) always may.
func (c Checker) Usable(ctx context.Context, id *string) error {
	if id == nil || *id == "" {
		return nil
	}
	i, err := c.repo.Get(ctx, *id)
	if err != nil {
		return err
	}
	return i.Usable()
}
