package oms

import (
	"context"
	"fmt"
	"sort"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// AutoRefundSettingsUseCase reads and switches, per refund route, whether
// the shop's new refunds are sent automatically (#295, part 2). A switch
// changes only refunds recorded afterwards.
type AutoRefundSettingsUseCase struct {
	db     *gorm.DB
	repo   omsDomain.AutoRefundSettingsRepository
	outbox eventrecord.Enqueuer
}

func NewAutoRefundSettingsUseCase(db *gorm.DB, repo omsDomain.AutoRefundSettingsRepository, outbox eventrecord.Enqueuer) *AutoRefundSettingsUseCase {
	return &AutoRefundSettingsUseCase{db: db, repo: repo, outbox: outbox}
}

// Get is every switchable route with the shop's switch.
func (uc *AutoRefundSettingsUseCase) Get(ctx context.Context) ([]omsDomain.AutoRefundRouteSetting, error) {
	var out []omsDomain.AutoRefundRouteSetting
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		out = s.List()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getAutoRefundSettings: %w", err)
	}
	return out, nil
}

// Update switches the routes in changes, leaving the others as they are,
// and raises oms.sales_order_refund_settings.updated when one changed.
func (uc *AutoRefundSettingsUseCase) Update(ctx context.Context, changes map[string]bool) ([]omsDomain.AutoRefundRouteSetting, error) {
	if err := omsDomain.ValidateAutoRefundChanges(changes); err != nil {
		return nil, fmt.Errorf("updateAutoRefundSettings: %w", err)
	}
	routes := make([]string, 0, len(changes))
	for route := range changes {
		routes = append(routes, route)
	}
	sort.Strings(routes)
	var out []omsDomain.AutoRefundRouteSetting
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		after := omsDomain.AutoRefundSettings{}
		for route, on := range before {
			after[route] = on
		}
		recorded := eventrecord.NewChanges()
		for _, route := range routes {
			on := changes[route]
			if err := uc.repo.Set(ctx, route, on); err != nil {
				return err
			}
			after[route] = on
			recorded.Set("automatic."+route, before.Automatic(route), on)
		}
		out = after.List()
		if len(recorded.Fields()) == 0 {
			return nil
		}
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderRefundSettingsUpdated, tenant.IDFromContext(ctx), recorded)
	})
	if err != nil {
		return nil, fmt.Errorf("updateAutoRefundSettings: %w", err)
	}
	return out, nil
}
