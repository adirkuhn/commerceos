//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// salesCode adds a sales VAT code to the shop in ctx.
func salesCode(t *testing.T, db *gorm.DB, ctx context.Context, name string, rate int) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		codes := []vat.Code{{TenantID: tenant.IDFromContext(ctx), Name: name, Kind: vat.Sales, RateBasisPoints: rate, Active: true}}
		if err := repositories.NewVATCodeRepo(db).CreateAll(ctx, codes); err != nil {
			return err
		}
		id = codes[0].ID
		return nil
	}))
	return id
}

func TestExternalTaxClassLinkRepo_Integration_UpsertFindListDelete(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	linkRepo := repositories.NewExternalTaxClassLinkRepo(db)
	classID := salesCode(t, db, ctx, "9% VAT", 900)

	var linkID string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		l := taxDomain.ExternalTaxClassLink{
			TenantID: tenantID, Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: classID,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := linkRepo.Upsert(ctx, &l); err != nil {
			return err
		}
		linkID = l.ID
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, linkID)

	var found *taxDomain.ExternalTaxClassLink
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		found, err = linkRepo.FindByProviderAndSlug(ctx, "woocommerce", "reduced-rate")
		return err
	})
	require.NoError(t, err)
	require.Equal(t, classID, found.VATCodeID)

	// Upserting the same (tenant, provider, slug) again repoints the
	// existing row -- same row ID, not a duplicate.
	otherClassID := salesCode(t, db, ctx, "0% VAT", 0)
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now2 := time.Now()
		l := taxDomain.ExternalTaxClassLink{
			TenantID: tenantID, Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: otherClassID,
			CreatedAt: now2, UpdatedAt: now2,
		}
		return linkRepo.Upsert(ctx, &l)
	})
	require.NoError(t, err)

	var listed []taxDomain.ExternalTaxClassLink
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		listed, err = linkRepo.List(ctx)
		return err
	})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, linkID, listed[0].ID)
	require.Equal(t, otherClassID, listed[0].VATCodeID)

	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return linkRepo.Delete(ctx, linkID)
	})
	require.NoError(t, err)

	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := linkRepo.FindByProviderAndSlug(ctx, "woocommerce", "reduced-rate")
		return err
	})
	require.ErrorIs(t, err, taxDomain.ErrExternalTaxClassLinkNotFound)
}

func TestExternalTaxClassLinkRepo_Integration_FindByProviderAndSlug_emptySlugIsValid(t *testing.T) {
	t.Parallel()
	// "" represents WooCommerce's own Standard rate -- must be a distinct,
	// findable row, not treated as "no slug"/skipped.
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	linkRepo := repositories.NewExternalTaxClassLinkRepo(db)
	classID := salesCode(t, db, ctx, "21% VAT", 2100)

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		l := taxDomain.ExternalTaxClassLink{TenantID: tenantID, Provider: "woocommerce", ExternalSlug: "", VATCodeID: classID, CreatedAt: now, UpdatedAt: now}
		return linkRepo.Upsert(ctx, &l)
	})
	require.NoError(t, err)

	var found *taxDomain.ExternalTaxClassLink
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		found, err = linkRepo.FindByProviderAndSlug(ctx, "woocommerce", "")
		return err
	})
	require.NoError(t, err)
	require.Equal(t, classID, found.VATCodeID)
}
