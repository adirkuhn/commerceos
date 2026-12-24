//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// fuelLine is 40.25 l at 1.879, the #293 example.
func fuelLine(s incomingSeed) incoming.Line {
	l := incoming.Line{Description: "Diesel", QuantityMilli: 40250, VATCodeID: &s.vatID, VATRateBasisPoints: 2100, LedgerAccountID: &s.expense}
	l.SetUnitPriceE4(18790)
	return l
}

// A unit price with 3 decimals is stored and read back exactly: by the
// document, by duplicate detection and in a reading's line choice.
func TestIncomingRepos_KeepTheExactUnitPrice(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		d, err := incoming.New(tid, incoming.Receipt, "EUR", day)
		require.NoError(t, err)
		require.NoError(t, d.Revise(incoming.Input{DocumentDate: &day, Currency: "EUR", PricesIncludeTax: true,
			Lines: []incoming.Line{fuelLine(s)}}, day))
		require.NoError(t, repo.Create(ctx, d))

		got, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		require.Len(t, got.Lines, 1)
		assert.Equal(t, int64(18790), got.Lines[0].UnitPriceE4())
		assert.Equal(t, int64(188), got.Lines[0].UnitPriceMinor)
		tot := got.Totals()
		assert.Equal(t, []int64{7563, 1313, 6250}, []int64{tot.Gross, tot.VAT, tot.Net})

		got.Lines[0].SetUnitPriceE4(18800)
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(0), again.Lines[0].UnitPriceFractionE4, "saving whole cents clears the fraction")
		again.Lines[0].SetUnitPriceE4(-18790)
		require.NoError(t, repo.Update(ctx, again))

		stored, err := repo.AllStored(ctx)
		require.NoError(t, err)
		require.Len(t, stored, 1)
		require.Len(t, stored[0].Lines, 1)
		assert.Equal(t, int64(-18790), stored[0].Lines[0].UnitPriceE4(), "duplicate detection compares the exact totals")

		now := day
		rec := incoming.NewRecognition(*d, now)
		rec.LineChoice = &incoming.LineChoice{Lines: []incoming.Line{fuelLine(s)}, PricesIncludeTax: true}
		require.NoError(t, repo.SaveRecognition(ctx, rec))
		r, err := repo.GetRecognition(ctx, d.ID)
		require.NoError(t, err)
		require.NotNil(t, r.LineChoice)
		require.Len(t, r.LineChoice.Lines, 1)
		assert.Equal(t, int64(18790), r.LineChoice.Lines[0].UnitPriceE4())
		assert.Equal(t, int64(7563), r.LineChoice.Totals().Gross)
		return nil
	}))
}

// The database refuses a fraction that is not below the cent.
func TestIncomingDocumentRepo_RefusesAFractionOfACentOrMore(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(db)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s := seedIncoming(t, ctx, db)
		l := fuelLine(s)
		l.UnitPriceFractionE4 = 90
		d := &incoming.Document{TenantID: tid, Kind: incoming.Receipt, Status: incoming.Draft, Currency: "EUR",
			Lines: []incoming.Line{l}, CreatedAt: day, UpdatedAt: day}
		return repo.Create(ctx, d)
	})
	assert.Error(t, err)
}
