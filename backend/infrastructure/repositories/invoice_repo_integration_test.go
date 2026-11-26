//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func seedVATCode(t *testing.T, ctx context.Context, db repositories.VATCodeRepo, tenantID string) string {
	t.Helper()
	codes := []vat.Code{{TenantID: tenantID, Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Active: true}}
	require.NoError(t, db.CreateAll(ctx, codes))
	return codes[0].ID
}

func TestInvoiceRepo_DraftRoundTripsThenIssues(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		inv := &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld", City: "Utrecht"}, Reference: "PO-7",
			Lines: []invoices.Line{
				{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: &vatID, VATRateBasisPoints: 2100},
				{Description: "Delivery", QuantityMilli: 1000, UnitPriceMinor: 495, VATCodeID: &vatID, VATRateBasisPoints: 2100},
			},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, repo.Create(ctx, inv))
		require.NotEmpty(t, inv.ID)

		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, "Jan Voorbeeld", got.BillTo.Name)
		require.Len(t, got.Lines, 2)
		assert.Equal(t, "Coffee beans", got.Lines[0].Description)
		assert.Equal(t, int64(2000), got.Lines[0].QuantityMilli)
		assert.Equal(t, int64(2500+495), got.Totals().Net)

		got.Lines = got.Lines[:1]
		n, err := repo.NextNumber(ctx, 2026)
		require.NoError(t, err)
		require.NoError(t, got.Issue(invoices.FormatNumber(2026, n), time.Date(2026, 11, 26, 15, 0, 0, 0, time.UTC)))
		require.NoError(t, repo.Update(ctx, got))

		again, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, "2026-0001", again.Number)
		assert.Equal(t, invoices.Issued, again.Status)
		assert.Equal(t, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), *again.DueDate)
		assert.Len(t, again.Lines, 1)
		return nil
	}))
}

func TestInvoiceRepo_NumbersCountUpPerYear(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	_, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, want := range []int{1, 2, 3} {
			n, err := repo.NextNumber(ctx, 2026)
			require.NoError(t, err)
			assert.Equal(t, want, n)
		}
		n, err := repo.NextNumber(ctx, 2027)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "a new year starts again")
		return nil
	}))
}

func TestInvoiceRepo_ListFiltersAndSearches(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, name := range []string{"Jan Voorbeeld", "Crème Supplies"} {
			require.NoError(t, repo.Create(ctx, &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: name}, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
		}
		all, err := repo.List(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Len(t, all, 2)

		found, err := repo.List(ctx, invoices.Filter{Query: "crème"})
		require.NoError(t, err)
		require.Len(t, found, 1)
		assert.Equal(t, "Crème Supplies", found[0].BillTo.Name)

		issued, err := repo.List(ctx, invoices.Filter{Status: invoices.Issued})
		require.NoError(t, err)
		assert.Empty(t, issued)

		require.NoError(t, repo.Delete(ctx, found[0].ID))
		_, err = repo.Get(ctx, found[0].ID)
		assert.ErrorIs(t, err, invoices.ErrNotFound)
		return nil
	}))
}

func TestInvoiceRepo_TenantsCannotSeeEachOther(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	gdb := newAppRoleDB(t, dsn)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	var id string

	require.NoError(t, tenant.WithTenant(ctxA, gdb, func(ctx context.Context) error {
		inv := &invoices.Invoice{TenantID: tenantA, Status: invoices.Draft, Currency: "EUR", Language: "en", CreatedAt: time.Now(), UpdatedAt: time.Now()}
		err := repo.Create(ctx, inv)
		id = inv.ID
		return err
	}))
	require.NoError(t, tenant.WithTenant(ctxB, gdb, func(ctx context.Context) error {
		_, err := repo.Get(ctx, id)
		assert.ErrorIs(t, err, invoices.ErrNotFound)
		list, err := repo.List(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Empty(t, list)
		return nil
	}))
}
