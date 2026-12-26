//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestWooRefundMethodRepo_Integration(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewWooRefundMethodRepo(db)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, superDB, ctxA)
	in := func(ctx context.Context, fn func(ctx context.Context) error) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, db, fn))
	}
	age := 30
	monday := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	in(ctxA, func(ctx context.Context) error {
		got, err := repo.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, got)
		one, err := repo.Get(ctx, "stripe")
		require.NoError(t, err)
		assert.Nil(t, one, "not saved")

		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "stripe", "Card (old title)", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "Stripe", "Card", monday.Add(time.Hour))
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "bacs", "Bank transfer", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "", "", monday)
		seedPaidOrder(t, ctx, db, warehouseID, "pos", "card", "Card", monday)

		return repo.Save(ctx, []omsDomain.WooRefundMethod{
			{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age, RecheckAfterHours: 48},
			{PaymentMethod: "bacs", Mode: omsDomain.WooRefundRecordOnly},
		})
	})

	in(ctxA, func(ctx context.Context) error {
		seen, err := repo.Seen(ctx)
		require.NoError(t, err)
		assert.Equal(t, []omsDomain.WooRefundMethodSeen{
			{PaymentMethod: "", Title: "", Orders: 1},
			{PaymentMethod: "bacs", Title: "Bank transfer", Orders: 1},
			{PaymentMethod: "stripe", Title: "Card", Orders: 2},
		}, seen, "WooCommerce orders only, any case, the last order's title")

		got, err := repo.List(ctx)
		require.NoError(t, err)
		assert.Equal(t, []omsDomain.WooRefundMethod{
			{PaymentMethod: "bacs", Mode: omsDomain.WooRefundRecordOnly},
			{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age, RecheckAfterHours: 48},
		}, got)

		one, err := repo.Get(ctx, " STRIPE ")
		require.NoError(t, err)
		require.NotNil(t, one, "found in any case")
		assert.Equal(t, omsDomain.WooRefundThroughGateway, one.Mode)

		// Saving again replaces the setting.
		require.NoError(t, repo.Save(ctx, []omsDomain.WooRefundMethod{{PaymentMethod: "stripe", Mode: omsDomain.WooRefundByHand}}))
		one, err = repo.Get(ctx, "stripe")
		require.NoError(t, err)
		assert.Equal(t, omsDomain.WooRefundMethod{PaymentMethod: "stripe", Mode: omsDomain.WooRefundByHand}, *one)
		return nil
	})

	in(ctxB, func(ctx context.Context) error {
		got, err := repo.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, got, "another shop's settings are not seen")
		seen, err := repo.Seen(ctx)
		require.NoError(t, err)
		assert.Empty(t, seen)
		one, err := repo.Get(ctx, "stripe")
		require.NoError(t, err)
		assert.Nil(t, one)
		return nil
	})

	assert.Error(t, repo.Save(context.Background(), []omsDomain.WooRefundMethod{{PaymentMethod: "x", Mode: omsDomain.WooRefundByHand}}), "outside a transaction")
	_, err := repo.List(context.Background())
	assert.Error(t, err)
}

// The database refuses what the domain refuses.
func TestWooRefundMethodRepo_Integration_checks(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	zero, tooOld := 0, 4000
	for name, m := range map[string]omsDomain.WooRefundMethod{
		"mode":   {PaymentMethod: "x", Mode: "sometimes"},
		"age":    {PaymentMethod: "x", Mode: omsDomain.WooRefundByHand, MaxOrderAgeDays: &zero},
		"oldest": {PaymentMethod: "x", Mode: omsDomain.WooRefundByHand, MaxOrderAgeDays: &tooOld},
		"hours":  {PaymentMethod: "x", Mode: omsDomain.WooRefundByHand, RecheckAfterHours: 721},
	} {
		err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			return repositories.NewWooRefundMethodRepo(db).Save(ctx, []omsDomain.WooRefundMethod{m})
		})
		assert.Error(t, err, name)
	}
}
