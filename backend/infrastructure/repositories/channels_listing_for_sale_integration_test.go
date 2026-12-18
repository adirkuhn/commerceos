//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A new offer's for-sale recheck is written by Update, found by the job
// once due (across tenants, as super admin), and cleared by Update.
func TestProductChannelListingRepo_Integration_ForSaleRechecksDue(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, _ := seedProductSKUWarehouse(t, db, ctx)
	productID := skuIDToProductID(t, db, ctx, skuID)
	listingID, _ := seedListing(t, db, ctx, productID)
	listingRepo := repositories.NewProductChannelListingRepo(db)
	now := time.Now().UTC().Truncate(time.Second)
	admin := tenant.WithSuperAdmin(context.Background())

	due := func(at time.Time) []string {
		var ids []string
		require.NoError(t, tenant.WithTenant(admin, db, func(ctx context.Context) error {
			ls, err := listingRepo.ListForSaleRechecksDue(ctx, at, 500)
			for _, l := range ls {
				ids = append(ids, l.ID)
			}
			return err
		}))
		return ids
	}

	require.NotContains(t, due(now.Add(time.Hour)), listingID, "nothing pending")

	recheck := now.Add(5 * time.Minute)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		l, err := listingRepo.FindByID(ctx, listingID)
		require.NoError(t, err)
		l.ForSaleRecheckAt = &recheck
		return listingRepo.Update(ctx, l)
	}))

	require.NotContains(t, due(now), listingID, "not due yet")
	require.Contains(t, due(recheck), listingID)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		l, err := listingRepo.FindByID(ctx, listingID)
		require.NoError(t, err)
		require.NotNil(t, l.ForSaleRecheckAt)
		require.True(t, recheck.Equal(*l.ForSaleRecheckAt))
		l.ForSaleRecheckAt = nil
		require.NoError(t, listingRepo.Update(ctx, l))

		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		var plan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT * FROM product_channel_listings WHERE for_sale_recheck_at IS NOT NULL AND for_sale_recheck_at <= now() ORDER BY for_sale_recheck_at LIMIT 200`).Scan(&plan).Error)
		require.Contains(t, strings.Join(plan, "\n"), "product_channel_listings_for_sale_recheck_idx")
		return nil
	}))
	require.NotContains(t, due(now.Add(time.Hour)), listingID, "cleared")
}
