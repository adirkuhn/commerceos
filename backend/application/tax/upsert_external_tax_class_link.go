package tax

import (
	"context"
	"fmt"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"strings"
	"time"

	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// UpsertExternalTaxClassLinkInput.ExternalSlug deliberately has no
// required-non-empty validation -- "" is a legitimate value (e.g.
// WooCommerce's own Standard rate).
type UpsertExternalTaxClassLinkInput struct {
	Provider     string
	ExternalSlug string
	VATCodeID    string
}

type UpsertExternalTaxClassLinkUseCase struct {
	db       *gorm.DB
	linkRepo taxDomain.ExternalTaxClassLinkRepository
	codes    vat.Repository
	outbox   eventrecord.Enqueuer
}

func NewUpsertExternalTaxClassLinkUseCase(db *gorm.DB, linkRepo taxDomain.ExternalTaxClassLinkRepository, codes vat.Repository, outbox eventrecord.Enqueuer) *UpsertExternalTaxClassLinkUseCase {
	return &UpsertExternalTaxClassLinkUseCase{db: db, linkRepo: linkRepo, codes: codes, outbox: outbox}
}

func (uc *UpsertExternalTaxClassLinkUseCase) Execute(ctx context.Context, in UpsertExternalTaxClassLinkInput) (*taxDomain.ExternalTaxClassLink, error) {
	provider := strings.TrimSpace(in.Provider)
	if provider == "" {
		return nil, fmt.Errorf("upsertExternalTaxClassLink: %w", taxDomain.ErrProviderRequired)
	}

	var link taxDomain.ExternalTaxClassLink
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		codes, err := uc.codes.List(ctx)
		if err != nil {
			return err
		}
		if !isSalesCode(codes, in.VATCodeID) {
			return taxDomain.ErrUnknownVATCode
		}
		now := time.Now()
		link = taxDomain.ExternalTaxClassLink{
			TenantID: tenant.IDFromContext(ctx), Provider: provider, ExternalSlug: in.ExternalSlug,
			VATCodeID: in.VATCodeID, CreatedAt: now, UpdatedAt: now,
		}
		if err := uc.linkRepo.Upsert(ctx, &link); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ExternalTaxClassLinkSet, link.ID, eventrecord.Data{
			"provider": link.Provider, "external_slug": link.ExternalSlug, "vat_code_id": link.VATCodeID,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("upsertExternalTaxClassLink: %w", err)
	}
	return &link, nil
}

func isSalesCode(codes []vat.Code, id string) bool {
	for _, c := range codes {
		if c.ID == id && c.Kind == vat.Sales {
			return true
		}
	}
	return false
}
