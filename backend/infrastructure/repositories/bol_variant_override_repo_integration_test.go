//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// seedTwoVariants is a product with two variants.
func seedTwoVariants(t *testing.T, db *gorm.DB, ctx context.Context) (productID string, variantIDs []string) {
	t.Helper()
	now := time.Now()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		product := &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "Carne Seca", Slug: "carne-seca-bol", HasVariants: true,
			Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewProductRepo(db).Create(ctx, product); err != nil {
			return err
		}
		productID = product.ID
		for _, name := range []string{"250 g", "500 g"} {
			v := &pmsDomain.Variant{TenantID: tenant.IDFromContext(ctx), ProductID: product.ID, Name: name, CreatedAt: now, UpdatedAt: now}
			if err := repositories.NewVariantRepo(db).Create(ctx, v); err != nil {
				return err
			}
			variantIDs = append(variantIDs, v.ID)
		}
		return nil
	}))
	return productID, variantIDs
}

func TestBolVariantOverrideRepo_Integration_SaveListDelete(t *testing.T) {
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewBolVariantOverrideRepo(db)
	connID := seedConnectionOf(t, db, ctx, integrationsDomain.ProviderBol)
	productID, variants := seedTwoVariants(t, db, ctx)
	ean, name, price := "4006381333931", "Carne Seca 500 g", int64(2499)

	save := func(o channelsDomain.BolVariantOverride) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o.TenantID, o.ConnectionID, o.CreatedAt, o.UpdatedAt = tenant.IDFromContext(ctx), connID, time.Now(), time.Now()
			return repo.Save(ctx, &o)
		}))
	}
	list := func() []channelsDomain.BolVariantOverride {
		var out []channelsDomain.BolVariantOverride
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			out, err = repo.ListByProductAndConnection(ctx, productID, connID)
			return err
		}))
		return out
	}

	save(channelsDomain.BolVariantOverride{VariantID: variants[1], EANOverride: &ean})
	save(channelsDomain.BolVariantOverride{VariantID: variants[1], NameOverride: &name, CustomPriceMinorUnits: &price})
	got := list()
	require.Len(t, got, 1, "one row per variant and connection")
	assert.Nil(t, got[0].EANOverride, "saving replaces the row's values")
	assert.Equal(t, name, *got[0].NameOverride)
	assert.Equal(t, price, *got[0].CustomPriceMinorUnits)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Delete(ctx, variants[1], connID) }))
	assert.Empty(t, list())
}

func TestMigration900_Integration_rulesAndDown(t *testing.T) {
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	connID := seedConnectionOf(t, db, ctx, integrationsDomain.ProviderBol)
	_, variants := seedTwoVariants(t, db, ctx)
	insert := func(sql string, args ...any) error {
		return tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			tx, _ := txctx.FromContext(ctx)
			return tx.Exec(sql, args...).Error
		})
	}
	const into = `INSERT INTO bol_variant_overrides (tenant_id, variant_id, connection_id, ean_override, custom_price_minor_units) VALUES (current_setting('app.current_tenant')::uuid, ?, ?, ?, ?)`

	assert.Error(t, insert(into, variants[0], connID, nil, nil), "an override that changes nothing is not stored")
	assert.Error(t, insert(into, variants[0], connID, nil, 0), "the price must be positive")
	require.NoError(t, insert(into, variants[0], connID, "4006381333931", nil))
	assert.Error(t, insert(`DELETE FROM integration_connections WHERE id = ?`, connID), "a connection with overrides is not deleted with them")
	require.NoError(t, insert(`DELETE FROM variants WHERE id = ?`, variants[0]), "a deleted variant takes its overrides along")

	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 254))
	var exists bool
	require.NoError(t, db.Raw(`SELECT to_regclass('bol_variant_overrides') IS NOT NULL`).Scan(&exists).Error)
	assert.False(t, exists)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 900))
}
