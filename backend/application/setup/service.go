// Package setup serves the first-run set-up checklist (domain/setup): it
// reads the shop's state into the checklist, hides or brings it back, and
// keeps the shop's modules as they are.
package setup

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Store reads what the checklist needs beyond the settings and keeps
// whether it is hidden; it runs in the caller's tenant transaction.
type Store interface {
	// Read fills the facts other than Modules, ModulesChosen, Profile and
	// Timezone.
	Read(ctx context.Context) (setup.Facts, error)
	SetDismissed(ctx context.Context, at time.Time, by string) error
	ClearDismissed(ctx context.Context) error
}

// Deps are what the service needs.
type Deps struct {
	DB       *gorm.DB
	Store    Store
	Modules  settings.ModuleRepository
	Profiles settings.CompanyProfileRepository
	Settings settings.Repository
	Outbox   eventrecord.Enqueuer
	Now      func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Get is the caller's shop's checklist, for owners and admins.
func (s *Service) Get(ctx context.Context) (setup.Checklist, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return setup.Checklist{}, setup.ErrAdminOnly
	}
	var out setup.Checklist
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) (err error) {
		out, err = s.build(ctx)
		return err
	})
	if err != nil {
		return setup.Checklist{}, fmt.Errorf("setupChecklist: %w", err)
	}
	return out, nil
}

// Dismiss hides the checklist for the whole shop.
func (s *Service) Dismiss(ctx context.Context) (setup.Checklist, error) {
	return s.write(ctx, "dismissSetupChecklist", events.SetupChecklistDismissed, func(ctx context.Context) error {
		return s.d.Store.SetDismissed(ctx, s.d.Now().UTC(), tenant.UserIDFromContext(ctx))
	})
}

// Restore brings a hidden checklist back.
func (s *Service) Restore(ctx context.Context) (setup.Checklist, error) {
	return s.write(ctx, "restoreSetupChecklist", events.SetupChecklistRestored, s.d.Store.ClearDismissed)
}

func (s *Service) write(ctx context.Context, op string, action events.ActionType, change func(context.Context) error) (setup.Checklist, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return setup.Checklist{}, setup.ErrAdminOnly
	}
	var out setup.Checklist
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := change(ctx); err != nil {
			return err
		}
		c, err := s.build(ctx)
		if err != nil {
			return err
		}
		out = c
		return eventrecord.Record(ctx, s.d.Outbox, action, tenant.IDFromContext(ctx),
			eventrecord.Data{"done": c.Done, "total": c.Total})
	})
	if err != nil {
		return setup.Checklist{}, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// KeepModules saves every module's current state as the shop's own
// choice, so a shop happy with the defaults can say so in one step.
func (s *Service) KeepModules(ctx context.Context) (setup.Checklist, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return setup.Checklist{}, setup.ErrAdminOnly
	}
	var out setup.Checklist
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		choices, err := s.d.Modules.Choices(ctx)
		if err != nil {
			return err
		}
		at, on := s.d.Now().UTC(), 0
		for _, m := range settings.NewModuleSet(choices).List() {
			if m.Enabled {
				on++
			}
			if err := s.d.Modules.SetChoice(ctx, m.ID, m.Enabled, at); err != nil {
				return err
			}
		}
		if out, err = s.build(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.ModulesConfirmed, tenant.IDFromContext(ctx), eventrecord.Data{"enabled": on})
	})
	if err != nil {
		return setup.Checklist{}, fmt.Errorf("keepModules: %w", err)
	}
	return out, nil
}

func (s *Service) build(ctx context.Context) (setup.Checklist, error) {
	f, err := s.d.Store.Read(ctx)
	if err != nil {
		return setup.Checklist{}, err
	}
	choices, err := s.d.Modules.Choices(ctx)
	if err != nil {
		return setup.Checklist{}, err
	}
	f.Modules, f.ModulesChosen = settings.NewModuleSet(choices), len(choices) > 0
	if f.Profile, err = s.d.Profiles.Get(ctx); err != nil {
		return setup.Checklist{}, err
	}
	st, err := s.d.Settings.Get(ctx)
	if err != nil {
		return setup.Checklist{}, err
	}
	if st != nil && settings.ValidateTimezone(st.Timezone) == nil {
		f.Timezone = st.Timezone
	}
	return setup.Build(f), nil
}
