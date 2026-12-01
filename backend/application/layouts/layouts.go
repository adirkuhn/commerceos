// Package layouts holds the use cases for a shop's document layouts.
package layouts

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service keeps a shop's named layouts per type of document, one of each
// type its default.
type Service struct {
	db     *gorm.DB
	repo   layouts.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewService(db *gorm.DB, repo layouts.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// List is the shop's layouts by type (in the order of layouts.Kinds), then
// name; a type without any prints in the standard layout.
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

// Create adds a layout for documents of kind k. The kind's first layout is
// its default.
func (s *Service) Create(ctx context.Context, k layouts.Kind, name string, in layouts.Input) (*layouts.Layout, error) {
	l, err := layouts.New(tenant.IDFromContext(ctx), k, name, in, s.now())
	if err != nil {
		return nil, fmt.Errorf("createLayout: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		all, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		l.IsDefault = layouts.For(all, k).ID == ""
		if err := s.repo.Create(ctx, l); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutCreated, l.ID,
			eventrecord.Data{"kind": string(k), "name": l.Name, "style": string(l.Style), "is_default": l.IsDefault})
	})
	if err != nil {
		return nil, fmt.Errorf("createLayout: %w", err)
	}
	return l, nil
}

// Update renames a layout and replaces its content.
func (s *Service) Update(ctx context.Context, id, name string, in layouts.Input) (*layouts.Layout, error) {
	var l *layouts.Layout
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if l, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := *l
		if err := l.Rename(name, s.now()); err != nil {
			return err
		}
		if err := l.Revise(in, s.now()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, l); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutUpdated, l.ID, eventrecord.NewChanges().
			Set("name", before.Name, l.Name).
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
		return nil, fmt.Errorf("updateLayout: %w", err)
	}
	return l, nil
}

// MakeDefault makes a layout its type's default: documents of the type
// that pick no layout print in it.
func (s *Service) MakeDefault(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		l, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if l.IsDefault {
			return nil
		}
		if err := s.repo.MakeDefault(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutMadeDefault, id, eventrecord.Data{"kind": string(l.Kind)})
	})
	if err != nil {
		return fmt.Errorf("makeLayoutDefault: %w", err)
	}
	return nil
}

// Delete removes a layout; documents that picked it print in their type's
// default. A type's default goes only as its last layout (then the type
// prints in the standard layout again).
func (s *Service) Delete(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		l, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		all, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		if err := layouts.CanDelete(all, *l); err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutDeleted, id, eventrecord.Data{"kind": string(l.Kind), "name": l.Name})
	})
	if err != nil {
		return fmt.Errorf("deleteLayout: %w", err)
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
