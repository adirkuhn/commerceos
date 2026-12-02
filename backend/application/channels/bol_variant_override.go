package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/outbox"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// BolVariantOverrides reads and saves what each variant of a product sends
// to a Bol connection differently from the product (its EAN, title, price
// and reference).
type BolVariantOverrides struct {
	db         *gorm.DB
	repo       channelsDomain.BolVariantOverrideRepository
	variants   pmsDomain.VariantRepository
	outboxRepo outbox.Repository
}

func NewBolVariantOverrides(db *gorm.DB, repo channelsDomain.BolVariantOverrideRepository, variants pmsDomain.VariantRepository, outboxRepo outbox.Repository) *BolVariantOverrides {
	return &BolVariantOverrides{db: db, repo: repo, variants: variants, outboxRepo: outboxRepo}
}

// List is the product's variant overrides for the connection.
func (uc *BolVariantOverrides) List(ctx context.Context, productID, connectionID string) ([]channelsDomain.BolVariantOverride, error) {
	var out []channelsDomain.BolVariantOverride
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.ListByProductAndConnection(ctx, productID, connectionID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("bolVariantOverrides.List: %w", err)
	}
	return out, nil
}

// SaveBolVariantOverrideInput is one variant's own Bol values; blank
// fields follow the product.
type SaveBolVariantOverrideInput struct {
	ProductID, VariantID, ConnectionID string
	EANOverride, NameOverride          *string
	CustomPriceMinorUnits              *int64
	ReferenceOverride                  *string
}

// Save stores the variant's override, or removes it when every field is
// blank, and has the product synced again. It returns nil when nothing is
// left stored.
func (uc *BolVariantOverrides) Save(ctx context.Context, in SaveBolVariantOverrideInput) (*channelsDomain.BolVariantOverride, error) {
	o := channelsDomain.BolVariantOverride{
		VariantID: in.VariantID, ConnectionID: in.ConnectionID,
		EANOverride: in.EANOverride, NameOverride: in.NameOverride,
		CustomPriceMinorUnits: in.CustomPriceMinorUnits, ReferenceOverride: in.ReferenceOverride,
	}.Normalized()
	if err := o.Validate(); err != nil {
		return nil, fmt.Errorf("bolVariantOverrides.Save: %w", err)
	}
	var saved *channelsDomain.BolVariantOverride
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.belongs(ctx, in.ProductID, in.VariantID); err != nil {
			return err
		}
		if o.Empty() {
			if err := uc.repo.Delete(ctx, in.VariantID, in.ConnectionID); err != nil {
				return err
			}
		} else {
			now := time.Now()
			o.TenantID, o.CreatedAt, o.UpdatedAt = tenant.IDFromContext(ctx), now, now
			if err := uc.repo.Save(ctx, &o); err != nil {
				return err
			}
			saved = &o
		}
		// Same as the product's own Bol settings: a change is synced.
		event := events.ProductChanged{
			Base:     events.Base{EventID: idgen.NewV4(), OccurredAt: time.Now()},
			TenantID: tenant.IDFromContext(ctx), ProductID: in.ProductID,
		}
		payload, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("marshal event: %w", err)
		}
		return uc.outboxRepo.Enqueue(ctx, event.EventName(), event.EventID, payload, event.OccurredAt)
	})
	if err != nil {
		return nil, fmt.Errorf("bolVariantOverrides.Save: %w", err)
	}
	return saved, nil
}

func (uc *BolVariantOverrides) belongs(ctx context.Context, productID, variantID string) error {
	variants, err := uc.variants.ListByProduct(ctx, productID)
	if err != nil {
		return err
	}
	for _, v := range variants {
		if v.ID == variantID {
			return nil
		}
	}
	return pmsDomain.ErrVariantNotFound
}
