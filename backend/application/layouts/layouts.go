// Package layouts holds the use cases for a shop's document layouts.
package layouts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service keeps a shop's layouts, at most one per type of document.
type Service struct {
	db     *gorm.DB
	repo   layouts.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewService(db *gorm.DB, repo layouts.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// List is the shop's own layouts, in the order of layouts.Kinds; a kind
// left out prints in the standard layout.
func (s *Service) List(ctx context.Context) ([]layouts.Layout, error) {
	var out []layouts.Layout
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listLayouts: %w", err)
	}
	return out, nil
}

// Save lays out documents of kind k: it makes the kind's layout, or saves
// over it.
func (s *Service) Save(ctx context.Context, k layouts.Kind, in layouts.Input) (*layouts.Layout, error) {
	fresh, err := layouts.New(tenant.IDFromContext(ctx), k, in, s.now())
	if err != nil {
		return nil, fmt.Errorf("saveLayout: %w", err)
	}
	var l *layouts.Layout
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		existing, err := s.repo.ByKind(ctx, k)
		switch {
		case errors.Is(err, layouts.ErrNotFound):
			l = fresh
			if err := s.repo.Create(ctx, l); err != nil {
				return err
			}
			return eventrecord.Record(ctx, s.outbox, events.LayoutCreated, l.ID, eventrecord.Data{"kind": string(k), "style": string(l.Style)})
		case err != nil:
			return err
		}
		l = existing
		before := *l
		if err := l.Revise(in, s.now()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, l); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutUpdated, l.ID, eventrecord.NewChanges().
			Set("style", string(before.Style), string(l.Style)).
			Set("accent_color", before.AccentColor, l.AccentColor).
			Set("font", string(before.Font), string(l.Font)).
			Set("logo_side", string(before.LogoSide), string(l.LogoSide)).
			Set("address_side", string(before.AddressSide), string(l.AddressSide)).
			Set("footer", before.Footer, l.Footer).
			Set("has_logo", before.Logo != nil, l.Logo != nil).
			Set("logo_size", string(before.LogoSize), string(l.LogoSize)).
			Set("text_size", string(before.TextSize), string(l.TextSize)).
			Set("hidden_details", joined(before.HiddenDetails), joined(l.HiddenDetails)).
			Set("hidden_facts", joined(before.HiddenFacts), joined(l.HiddenFacts)).
			Set("hide_payment_text", before.HidePaymentText, l.HidePaymentText).
			Set("show_payment_qr", before.ShowPaymentQR, l.ShowPaymentQR))
	})
	if err != nil {
		return nil, fmt.Errorf("saveLayout: %w", err)
	}
	return l, nil
}

// Reset drops the shop's layout for kind k: its documents print in the
// standard layout again.
func (s *Service) Reset(ctx context.Context, k layouts.Kind) error {
	if err := k.Check(); err != nil {
		return fmt.Errorf("resetLayout: %w", err)
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		l, err := s.repo.ByKind(ctx, k)
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, k); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutDeleted, l.ID, eventrecord.Data{"kind": string(k)})
	})
	if err != nil {
		return fmt.Errorf("resetLayout: %w", err)
	}
	return nil
}

// joined writes a set of options as one comma-separated value.
func joined[T ~string](list []T) string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return strings.Join(out, ",")
}
