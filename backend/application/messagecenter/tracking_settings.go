package messagecenter

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TrackingSettingsUseCase reads and changes which orders get the parcel
// messages (#343).
type TrackingSettingsUseCase struct {
	db     *gorm.DB
	repo   mcDomain.TrackingSettingsRepository
	outbox eventrecord.Enqueuer
}

func NewTrackingSettingsUseCase(db *gorm.DB, repo mcDomain.TrackingSettingsRepository, outbox eventrecord.Enqueuer) *TrackingSettingsUseCase {
	return &TrackingSettingsUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *TrackingSettingsUseCase) Get(ctx context.Context) (mcDomain.TrackingSettings, error) {
	var out mcDomain.TrackingSettings
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.Get(ctx)
		return err
	})
	if err != nil {
		return mcDomain.TrackingSettings{}, fmt.Errorf("getTrackingSettings: %w", err)
	}
	return out, nil
}

func (uc *TrackingSettingsUseCase) Update(ctx context.Context, in mcDomain.TrackingSettings) (mcDomain.TrackingSettings, error) {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		in.TenantID = tenant.IDFromContext(ctx)
		if before.WooCommerce == in.WooCommerce && before.WooCommerceRefunds == in.WooCommerceRefunds {
			return nil
		}
		if err := uc.repo.Save(ctx, in); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.TrackingSettingsUpdated, in.TenantID,
			eventrecord.NewChanges().Set("woocommerce", before.WooCommerce, in.WooCommerce).
				Set("woocommerce_refunds", before.WooCommerceRefunds, in.WooCommerceRefunds))
	})
	if err != nil {
		return mcDomain.TrackingSettings{}, fmt.Errorf("updateTrackingSettings: %w", err)
	}
	return in, nil
}
