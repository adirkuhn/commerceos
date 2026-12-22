package emailin

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithSenders lets the service keep the ignore list and show the skipped
// mails.
func (s *Service) WithSenders(senders emailin.SenderRepository, skipped emailin.SkippedRepository) *Service {
	s.senders, s.skipped = senders, skipped
	return s
}

// IgnoredSenders is the shop's ignore list.
func (s *Service) IgnoredSenders(ctx context.Context) ([]emailin.IgnoredSender, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var out []emailin.IgnoredSender
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		out, err = s.senders.ListIgnored(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listIgnoredSenders: %w", err)
	}
	return out, nil
}

// IgnoreSender puts an address or a whole domain on the ignore list; one
// there already is returned as it is.
func (s *Service) IgnoreSender(ctx context.Context, sender string) (*emailin.IgnoredSender, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	norm, err := emailin.NormalizeSender(sender)
	if err != nil {
		return nil, err
	}
	out := &emailin.IgnoredSender{TenantID: tenant.IDFromContext(ctx), Sender: norm, CreatedAt: s.now().UTC()}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if err := s.senders.AddIgnored(ctx, out); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingSenderIgnored, out.ID,
			eventrecord.Data{"domain": out.IsDomain(), "source": "settings"})
	})
	if err != nil {
		return nil, fmt.Errorf("ignoreSender: %w", err)
	}
	return out, nil
}

// UnignoreSender takes an entry off the ignore list.
func (s *Service) UnignoreSender(ctx context.Context, id string) error {
	if err := admin(ctx); err != nil {
		return err
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		list, err := s.senders.ListIgnored(ctx)
		if err != nil {
			return err
		}
		domain := false
		for _, e := range list {
			if e.ID == id {
				domain = e.IsDomain()
			}
		}
		if err := s.senders.DeleteIgnored(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingSenderUnignored, id, eventrecord.Data{"domain": domain})
	})
	if err != nil {
		return fmt.Errorf("unignoreSender: %w", err)
	}
	return nil
}

// SkippedMails are the newest mails that became no document.
func (s *Service) SkippedMails(ctx context.Context) ([]emailin.Skipped, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var out []emailin.Skipped
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		out, err = s.skipped.ListSkipped(ctx, emailin.SkippedShown)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listSkippedMails: %w", err)
	}
	return out, nil
}
