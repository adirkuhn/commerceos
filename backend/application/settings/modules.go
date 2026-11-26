package settings

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// ListModulesUseCase lists the shop's modules with their state.
type ListModulesUseCase struct {
	db   *gorm.DB
	repo settingsDomain.ModuleRepository
}

func NewListModulesUseCase(db *gorm.DB, repo settingsDomain.ModuleRepository) *ListModulesUseCase {
	return &ListModulesUseCase{db: db, repo: repo}
}

func (uc *ListModulesUseCase) Execute(ctx context.Context) ([]settingsDomain.ModuleState, error) {
	var out []settingsDomain.ModuleState
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		set, err := moduleSet(ctx, uc.repo)
		out = set.List()
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listModules: %w", err)
	}
	return out, nil
}

// UpdateModuleUseCase turns a module on or off and records
// settings.module.updated in the same transaction.
type UpdateModuleUseCase struct {
	db       *gorm.DB
	repo     settingsDomain.ModuleRepository
	outbox   eventrecord.Enqueuer
	starters map[settingsDomain.Module]ModuleStarter
}

// ModuleStarter prepares what a module needs the first time a shop turns
// it on, such as its country's VAT codes. It runs in the same transaction
// as the switch, so a failure leaves the module off.
type ModuleStarter interface {
	Start(ctx context.Context) error
}

// WithStarter runs s whenever module goes from off to on.
func (uc *UpdateModuleUseCase) WithStarter(module settingsDomain.Module, s ModuleStarter) *UpdateModuleUseCase {
	if uc.starters == nil {
		uc.starters = map[settingsDomain.Module]ModuleStarter{}
	}
	uc.starters[module] = s
	return uc
}

func NewUpdateModuleUseCase(db *gorm.DB, repo settingsDomain.ModuleRepository, outbox eventrecord.Enqueuer) *UpdateModuleUseCase {
	return &UpdateModuleUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *UpdateModuleUseCase) Execute(ctx context.Context, module string, enabled bool) ([]settingsDomain.ModuleState, error) {
	var out []settingsDomain.ModuleState
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		id, err := settingsDomain.ParseModule(module)
		if err != nil {
			return err
		}
		set, err := moduleSet(ctx, uc.repo)
		if err != nil {
			return err
		}
		before := set.Enabled(id)
		if err := set.Change(id, enabled); err != nil {
			return err
		}
		out = set.List()
		if settingsDomain.ModuleInfo(id).Mandatory {
			return nil // always on; nothing to store
		}
		if err := uc.repo.SetChoice(ctx, id, enabled, time.Now().UTC()); err != nil {
			return err
		}
		if s, ok := uc.starters[id]; ok && !before && set.Enabled(id) {
			if err := s.Start(ctx); err != nil {
				return err
			}
		}
		return eventrecord.Record(ctx, uc.outbox, events.ModuleUpdated, tenant.IDFromContext(ctx),
			eventrecord.NewChanges().Set(string(id), before, set.Enabled(id)))
	})
	if err != nil {
		return nil, fmt.Errorf("updateModule: %w", err)
	}
	return out, nil
}

// ModuleGate answers whether a module is on for the tenant in ctx; route
// guards and background jobs ask it.
type ModuleGate struct {
	db   *gorm.DB
	repo settingsDomain.ModuleRepository
}

func NewModuleGate(db *gorm.DB, repo settingsDomain.ModuleRepository) *ModuleGate {
	return &ModuleGate{db: db, repo: repo}
}

func (g *ModuleGate) Enabled(ctx context.Context, id settingsDomain.Module) (bool, error) {
	var on bool
	err := tenant.WithTenant(ctx, g.db, func(ctx context.Context) error {
		set, err := moduleSet(ctx, g.repo)
		on = set.Enabled(id)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("moduleGate: %w", err)
	}
	return on, nil
}

func moduleSet(ctx context.Context, repo settingsDomain.ModuleRepository) (settingsDomain.ModuleSet, error) {
	saved, err := repo.Choices(ctx)
	if err != nil {
		return settingsDomain.ModuleSet{}, err
	}
	return settingsDomain.NewModuleSet(saved), nil
}
