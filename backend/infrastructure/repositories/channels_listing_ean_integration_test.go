//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A listing keeps the EAN its offer was made for; it is written by Create
// and Update and found per connection by FindByExternalEAN.
func TestProductChannelListingRepo_Integration_ExternalEANRoundTrip(t *testing.T) {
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
