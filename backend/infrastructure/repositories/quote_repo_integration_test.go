//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func newQuote(t *testing.T, tenantID, name string, lines ...quotes.Line) *quotes.Quote {
	t.Helper()
	q, err := quotes.NewQuote(tenantID, quotes.Input{ReferenceText: name, DiscountBasisPoints: 3000, CurrencyCode: "EUR", Lines: lines},
		"user-1", time.Now().UTC().Truncate(time.Microsecond))
	require.NoError(t, err)
	return q
}

// storeFinal stores q and saves it under the shop's next number, as
// FinaliseQuoteUseCase does (the domain's checks are not the repo's).
func storeFinal(t *testing.T, ctx context.Context, repo *repositories.QuoteRepo, q *quotes.Quote) error {
	t.Helper()
	if err := repo.Create(ctx, q); err != nil {
		return err
	}
	n, err := repo.NextNumber(ctx, q.TenantID)
	if err != nil {
		return err
	}
	q.Number = n
	return repo.Update(ctx, q)
}

func quoteLine(qty, price int64) quotes.Line {
	return quotes.Line{ProductID: idgen.NewV4(), SKUID: idgen.NewV4(), Quantity: qty, UnitPriceMinorUnits: price}
}

// Runs as commerceos_app so RLS applies, like production.
func TestQuoteRepo_Integration_CRUDNumberingAndIsolation(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewQuoteRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	first := newQuote(t, tenantA, "Restaurant Sabor", quoteLine(100, 871), quoteLine(5, 1250))
	second := newQuote(t, tenantA, "Mercado Central")
	other := newQuote(t, tenantB, "Other shop")
	inA(func(ctx context.Context) error {
		require.NoError(t, storeFinal(t, ctx, repo, first))
		return storeFinal(t, ctx, repo, second)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return storeFinal(t, ctx, repo, other) }))
	assert.Equal(t, int64(1), first.Number)
	assert.Equal(t, int64(2), second.Number)
	assert.Equal(t, int64(1), other.Number, "numbering is per shop")

	// Read back with lines in order.
	inA(func(ctx context.Context) error {
		got, err := repo.FindByID(ctx, first.ID)
		require.NoError(t, err)
		assert.Equal(t, first.Lines, got.Lines)
		assert.Equal(t, "Restaurant Sabor", got.ReferenceText)
		assert.Equal(t, 3000, got.DiscountBasisPoints)
		assert.True(t, first.CreatedAt.Equal(got.CreatedAt))
		return nil
	})

	// Saving over replaces the lines.
	replacement := quoteLine(2, 500)
	inA(func(ctx context.Context) error {
		require.NoError(t, first.Revise(quotes.Input{ReferenceText: "Sabor (revised)", CurrencyCode: "EUR", Lines: []quotes.Line{replacement}}, time.Now().UTC()))
		require.NoError(t, repo.Update(ctx, first))
		got, err := repo.FindByID(ctx, first.ID)
		require.NoError(t, err)
		assert.Equal(t, []quotes.Line{replacement}, got.Lines)
		assert.Equal(t, "Sabor (revised)", got.ReferenceText)
		return nil
	})

	// List: newest save first, totals per quote, search by name or number.
	inA(func(ctx context.Context) error {
		list, total, err := repo.List(ctx, quotes.ListFilter{Limit: 50})
		require.NoError(t, err)
		assert.Equal(t, int64(2), total, "the other shop's quote is invisible")
		require.Len(t, list, 2)
		assert.Equal(t, first.ID, list[0].ID)
		assert.Equal(t, 1, list[0].LineCount)
		assert.Equal(t, int64(1000), list[0].TotalMinorUnits)
		assert.Equal(t, 0, list[1].LineCount)

		byName, _, err := repo.List(ctx, quotes.ListFilter{Search: "mercado", Limit: 50})
		require.NoError(t, err)
		require.Len(t, byName, 1)
		assert.Equal(t, second.ID, byName[0].ID)

		byNumber, _, err := repo.List(ctx, quotes.ListFilter{Search: "Q-0002", Limit: 50})
		require.NoError(t, err)
		require.Len(t, byNumber, 1)
		assert.Equal(t, second.ID, byNumber[0].ID)

		paged, total, err := repo.List(ctx, quotes.ListFilter{Limit: 1, Offset: 1})
		require.NoError(t, err)
		assert.Equal(t, int64(2), total)
		require.Len(t, paged, 1)
		assert.Equal(t, second.ID, paged[0].ID)
		return nil
	})

	// Another shop can neither read nor delete it.
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.FindByID(ctx, first.ID)
		assert.ErrorIs(t, err, quotes.ErrQuoteNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, first.ID), quotes.ErrQuoteNotFound)
		return nil
	}))

	// Deleting the newest quote doesn't hand its number out again.
	third := newQuote(t, tenantA, "After delete")
	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Delete(ctx, second.ID))
		_, err := repo.FindByID(ctx, second.ID)
		assert.ErrorIs(t, err, quotes.ErrQuoteNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, second.ID), quotes.ErrQuoteNotFound)
		return storeFinal(t, ctx, repo, third)
	})
	assert.Equal(t, int64(3), third.Number)
}

func TestQuoteRepo_Integration_aDraftHasNoNumberUntilFinal(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewQuoteRepo(db)
	tenantID, ctx := newTestTenant()
	draft := newQuote(t, tenantID, "Draft", quoteLine(1, 100))
	final := newQuote(t, tenantID, "Final", quoteLine(1, 100))

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, draft))
		require.NoError(t, storeFinal(t, ctx, repo, final))
		got, err := repo.FindByID(ctx, draft.ID)
		require.NoError(t, err)
		assert.True(t, got.IsDraft())

		yes, no := true, false
		drafts, n, err := repo.List(ctx, quotes.ListFilter{Drafts: &yes, Limit: 50})
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		require.Len(t, drafts, 1)
		assert.Equal(t, draft.ID, drafts[0].ID)
		assert.Zero(t, drafts[0].Number)
		finals, _, err := repo.List(ctx, quotes.ListFilter{Drafts: &no, Limit: 50})
		require.NoError(t, err)
		require.Len(t, finals, 1)
		assert.Equal(t, int64(1), finals[0].Number)
		return nil
	}))
}

func TestQuoteRepo_Integration_UpdateMissingIsNotFound(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewQuoteRepo(db)
	q := newQuote(t, tenantID, "Ghost")
	q.ID = idgen.NewV4()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		assert.ErrorIs(t, repo.Update(ctx, q), quotes.ErrQuoteNotFound)
		return nil
	}))
}

func TestQuoteRepo_Integration_Customer(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewQuoteRepo(db)
	customerRepo := repositories.NewCustomerRepo(db)
	tenantID, ctx := newTestTenant()

	q := newQuote(t, tenantID, "For Ana", quoteLine(1, 100))
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", LastName: "Souza", Email: "ana@sabor.nl"}
		require.NoError(t, customerRepo.Create(ctx, c))
		id := c.ID
		require.NoError(t, q.Revise(quotes.Input{ReferenceText: "For Ana", CustomerID: &id, CurrencyCode: "EUR", Lines: q.Lines}, time.Now().UTC()))
		require.NoError(t, repo.Create(ctx, q))

		got, err := repo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		assert.Equal(t, &quotes.CustomerRef{ID: id, Name: "Ana Souza", Email: "ana@sabor.nl"}, got.Customer)

		list, _, err := repo.List(ctx, quotes.ListFilter{Search: "souza", Limit: 10})
		require.NoError(t, err)
		require.Len(t, list, 1, "search finds a quote by its customer")
		assert.Equal(t, "Ana Souza", list[0].Customer.Name)

		require.NoError(t, customerRepo.Delete(ctx, id))
		got, err = repo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		assert.Nil(t, got.Customer, "deleting the customer keeps the quote")
		return nil
	}))
}

func TestQuoteRepo_Integration_aFreeLineRoundTrips(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewQuoteRepo(db)
	vatID := salesCode(t, db, ctx, "21% VAT", 2100)

	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		q := newQuote(t, tenantID, "Catering", quoteLine(2, 500),
			quotes.Line{Description: "Installation", Quantity: 1, UnitPriceMinorUnits: 5000, VATCodeID: &vatID})
		if err := repo.Create(ctx, q); err != nil {
			return err
		}
		id = q.ID
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := repo.FindByID(ctx, id)
		require.NoError(t, err)
		require.Len(t, got.Lines, 2)
		free := got.Lines[1]
		assert.True(t, free.IsFree())
		assert.Equal(t, "Installation", free.Description)
		assert.Equal(t, vatID, *free.VATCodeID)
		assert.Equal(t, int64(1000+5000), got.Total())
		return nil
	}))
}
