package tax

import "context"

type ExternalTaxClassLinkRepository interface {
	// Upsert inserts or updates by the (tenant_id, provider, external_slug)
	// unique constraint. Used both by import (auto-create on first sight of
	// a new slug) and by staff repointing an existing link to a different
	// VAT code.
	Upsert(ctx context.Context, l *ExternalTaxClassLink) error
	FindByID(ctx context.Context, id string) (*ExternalTaxClassLink, error)
	FindByProviderAndSlug(ctx context.Context, provider, externalSlug string) (*ExternalTaxClassLink, error)
	// List returns every link for the tenant across all providers.
	List(ctx context.Context) ([]ExternalTaxClassLink, error)
	Delete(ctx context.Context, id string) error
}
