//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A listing keeps the EAN its offer was made for; it is written by Create
// and Update and found per connection by FindByExternalEAN.
func TestProductChannelListingRepo_Integration_ExternalEANRoundTrip(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, _ := seedProductSKUWarehouse(t, db, ctx)
	productID := skuIDToProductID(t, db, ctx, skuID)
	listingID, connectionID := seedListing(t, db, ctx, productID)
	listingRepo := repositories.NewProductChannelListingRepo(db)
	const eanA, eanB = "2000000000015", "2000000000022"

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := listingRepo.FindByExternalEAN(ctx, connectionID, eanA)
		require.ErrorIs(t, err, channelsDomain.ErrListingNotFound, "an unknown EAN is not stored")
		_, err = listingRepo.FindByExternalEAN(ctx, connectionID, "")
		require.ErrorIs(t, err, channelsDomain.ErrListingNotFound, "'' never matches")

		l, err := listingRepo.FindByExternalID(ctx, connectionID, "999")
		require.NoError(t, err)
		require.Equal(t, "", l.ExternalEAN)
		l.ExternalEAN = eanA
		l.ExternalID = "offer-a"
		require.NoError(t, listingRepo.Update(ctx, l))

		found, err := listingRepo.FindByExternalEAN(ctx, connectionID, eanA)
		require.NoError(t, err)
		require.Equal(t, listingID, found.ID)
		require.Equal(t, "offer-a", found.ExternalID, "Update writes the offer id too")
		require.Equal(t, eanA, found.ExternalEAN)

		_, err = listingRepo.FindByExternalEAN(ctx, connectionID, eanB)
		require.ErrorIs(t, err, channelsDomain.ErrListingNotFound)

		// The lookup can use the partial index (the table is tiny here, so
		// the planner is told to avoid a sequential scan).
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		var plan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT * FROM product_channel_listings WHERE connection_id = '`+connectionID+`' AND external_ean = '`+eanA+`' AND external_ean <> ''`).Scan(&plan).Error)
		require.Contains(t, strings.Join(plan, "\n"), "product_channel_listings_connection_external_ean_idx")
		return nil
	})
	require.NoError(t, err)
}

// A Bol offer moving to the product that carries its EAN is an Update of
// its listing: the row keeps its id and offer, the old product has no
// listing left, and the offer still cannot be linked twice.
func TestProductChannelListingRepo_Integration_MoveToAnotherProduct(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, _ := seedProductSKUWarehouse(t, db, ctx)
	fromID := skuIDToProductID(t, db, ctx, skuID)
	listingID, connectionID := seedListing(t, db, ctx, fromID)
	listingRepo := repositories.NewProductChannelListingRepo(db)
	productRepo := repositories.NewProductRepo(db)

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		to := &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "Move target", Slug: "move-target", Status: pmsDomain.ProductStatusActive}
		require.NoError(t, productRepo.Create(ctx, to))

		l, err := listingRepo.FindByID(ctx, listingID)
		require.NoError(t, err)
		l.ProductID = to.ID
		l.VariantID = nil
		l.ExternalEAN = "2000000000015"
		require.NoError(t, listingRepo.Update(ctx, l))

		moved, err := listingRepo.FindByProductAndConnection(ctx, to.ID, connectionID)
		require.NoError(t, err)
		require.Equal(t, listingID, moved.ID)
		require.Equal(t, "999", moved.ExternalID)
		_, err = listingRepo.FindByProductAndConnection(ctx, fromID, connectionID)
		require.ErrorIs(t, err, channelsDomain.ErrListingNotFound)

		_, err = listingRepo.FindByID(ctx, "00000000-0000-0000-0000-000000000000")
		require.ErrorIs(t, err, channelsDomain.ErrListingNotFound)
		return nil
	})
	require.NoError(t, err)

	// The same offer for the old product again breaks the unique key.
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return listingRepo.Create(ctx, &channelsDomain.ProductChannelListing{
			TenantID: tenant.IDFromContext(ctx), ProductID: fromID, ConnectionID: connectionID,
			Provider: "woocommerce", ExternalID: "999", SyncStatus: channelsDomain.SyncStatusSynced,
		})
	})
	require.Error(t, err)
}
