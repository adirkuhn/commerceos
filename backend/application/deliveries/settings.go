// Package deliveries holds the use cases of the shop's own deliveries.
package deliveries

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// GetSettingsUseCase reads the tenant's delivery settings; empty (not nil)
// when none were ever saved.
type GetSettingsUseCase struct {
	db   *gorm.DB
	repo deliveriesDomain.SettingsRepository
}

func NewGetSettingsUseCase(db *gorm.DB, repo deliveriesDomain.SettingsRepository) *GetSettingsUseCase {
	return &GetSettingsUseCase{db: db, repo: repo}
}

func (uc *GetSettingsUseCase) Execute(ctx context.Context) (*deliveriesDomain.Settings, error) {
	var out *deliveriesDomain.Settings
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		if s == nil {
			empty := deliveriesDomain.NewSettings(tenant.IDFromContext(ctx), nil, nil)
			s = &empty
		}
		out = s
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getDeliverySettings: %w", err)
	}
	return out, nil
}

// UpdateSettingsInput replaces both lists.
type UpdateSettingsInput struct {
	OwnDeliveryMethods   []string
	ColdChainCategoryIDs []string
}

// UpdateSettingsUseCase saves the tenant's delivery settings. Owners and
// admins only.
type UpdateSettingsUseCase struct {
	db     *gorm.DB
	repo   deliveriesDomain.SettingsRepository
	outbox eventrecord.Enqueuer
}

func NewUpdateSettingsUseCase(db *gorm.DB, repo deliveriesDomain.SettingsRepository, outbox eventrecord.Enqueuer) *UpdateSettingsUseCase {
	return &UpdateSettingsUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *UpdateSettingsUseCase) Execute(ctx context.Context, in UpdateSettingsInput) (*deliveriesDomain.Settings, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("updateDeliverySettings: %w", deliveriesDomain.ErrSettingsForbidden)
	}
	var next deliveriesDomain.Settings
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		tenantID := tenant.IDFromContext(ctx)
		next = deliveriesDomain.NewSettings(tenantID, in.OwnDeliveryMethods, in.ColdChainCategoryIDs)
		next.UpdatedAt = time.Now()
		if err := uc.repo.Upsert(ctx, &next); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliverySettingsUpdated, tenantID,
			eventrecord.NewChanges().
				Set("own_delivery_methods", []string(before.Methods()), []string(next.OwnDeliveryMethods)).
				Set("cold_chain_category_ids", coldChain(before), next.ColdChainCategoryIDs))
	})
	if err != nil {
		return nil, fmt.Errorf("updateDeliverySettings: %w", err)
	}
	return &next, nil
}

func coldChain(s *deliveriesDomain.Settings) []string {
	if s == nil {
		return []string{}
	}
	return s.ColdChainCategoryIDs
}

// OwnDeliveryMethods is the shipping methods the shop delivers itself --
// what label creation checks (application/shipping.OwnDeliveryLabelGuard).
func (uc *GetSettingsUseCase) OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error) {
	s, err := uc.Execute(ctx)
	if err != nil {
		return nil, err
	}
	return s.Methods(), nil
}
