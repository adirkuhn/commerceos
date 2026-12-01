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

// Service keeps a shop's layouts. The first layout a shop makes is its
// default; the default cannot be deleted while others are left.
type Service struct {
	db     *gorm.DB
	repo   layouts.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewService(db *gorm.DB, repo layouts.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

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

func (s *Service) Get(ctx context.Context, id string) (*layouts.Layout, error) {
	var out *layouts.Layout
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getLayout: %w", err)
	}
	return out, nil
}

func (s *Service) Create(ctx context.Context, in layouts.Input) (*layouts.Layout, error) {
	l, err := layouts.New(tenant.IDFromContext(ctx), in, s.now())
	if err != nil {
		return nil, fmt.Errorf("createLayout: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		existing, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		if err := s.repo.Create(ctx, l); err != nil {
			return err
		}
		if len(existing) == 0 {
			if err := s.repo.SetDefaults(ctx, l.ID, layouts.Kinds); err != nil {
				return err
			}
			l.Defaults = append([]layouts.Kind(nil), layouts.Kinds...)
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutCreated, l.ID, eventrecord.Data{"name": l.Name, "style": string(l.Style), "default_for": joined(l.Defaults)})
	})
	if err != nil {
		return nil, fmt.Errorf("createLayout: %w", err)
	}
	return l, nil
}

func (s *Service) Update(ctx context.Context, id string, in layouts.Input) (*layouts.Layout, error) {
	var l *layouts.Layout
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if l, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := *l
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

func (s *Service) Delete(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		all, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		var target *layouts.Layout
		for i := range all {
			if all[i].ID == id {
				target = &all[i]
			}
		}
		if target == nil {
			return layouts.ErrNotFound
		}
		if len(target.Defaults) > 0 && len(all) > 1 {
			return layouts.ErrLastLayout
		}
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LayoutDeleted, id, eventrecord.Data{"name": target.Name})
	})
	if err != nil {
		return fmt.Errorf("deleteLayout: %w", err)
	}
	return nil
}

// SetDefaults makes the layout the default for exactly kinds (quote,
// order, invoice); kinds it held but is not given are left without one.
func (s *Service) SetDefaults(ctx context.Context, id string, kinds []layouts.Kind) (*layouts.Layout, error) {
	kinds, err := layouts.CheckKinds(kinds)
	if err != nil {
		return nil, fmt.Errorf("setLayoutDefaults: %w", err)
	}
	var l *layouts.Layout
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if l, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := joined(l.Defaults)
		if err := s.repo.SetDefaults(ctx, id, kinds); err != nil {
			return err
		}
		l.Defaults = kinds
		return eventrecord.Record(ctx, s.outbox, events.LayoutDefaultsChanged, id, eventrecord.NewChanges().Set("default_for", before, joined(kinds)))
	})
	if err != nil {
		return nil, fmt.Errorf("setLayoutDefaults: %w", err)
	}
	return l, nil
}

// joined writes a set of options as one comma-separated value.
func joined[T ~string](list []T) string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return strings.Join(out, ",")
}
