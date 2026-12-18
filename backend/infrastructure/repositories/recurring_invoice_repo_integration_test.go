//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestRecurringInvoiceRepo_Integration(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewRecurringInvoiceRepo(gdb)
	invoiceRepo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	var rec *invoices.Recurring

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		var customerID string
		require.NoError(t, gdb.WithContext(ctx).Raw(`INSERT INTO customers (tenant_id, first_name, last_name, billing_company, client_number, date_created, date_modified)
			VALUES (?, 'Jan', 'Voorbeeld', 'Example Shop B.V.', 'r-1', now(), now()) RETURNING id`, tenantID).Scan(&customerID).Error)
		end := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
		var err error
		rec, err = invoices.NewRecurring(tenantID, invoices.RecurringInput{CustomerID: customerID, Currency: "EUR", Every: 1, Unit: invoices.Month,
			StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), EndDate: &end,
			Lines: []invoices.RecurringLine{{Description: "Hosting", QuantityMilli: 1000, UnitPriceMinor: 2500, VATCodeID: &vatID}}}, "", now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, rec))

		got, err := repo.Get(ctx, rec.ID)
		require.NoError(t, err)
		assert.Equal(t, "Jan Voorbeeld", got.CustomerName, "named as customers are everywhere")
		assert.Equal(t, rec.Lines, got.Lines)
		assert.Equal(t, rec.NextDate, got.NextDate)
		assert.Equal(t, end, *got.EndDate)

		got.Advance()
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, rec.ID)
		require.NoError(t, err)
		assert.Equal(t, "2027-01-01", again.NextDate.Format("2006-01-02"))

		inv := &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", RecurringID: &rec.ID,
			Lines: []invoices.Line{{Description: "Hosting", QuantityMilli: 1000, UnitPriceMinor: 2500, VATCodeID: &vatID}}, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, invoiceRepo.Create(ctx, inv))
		made, err := invoiceRepo.List(ctx, invoices.Filter{RecurringID: rec.ID})
		require.NoError(t, err)
		require.Len(t, made, 1)
		assert.Equal(t, rec.ID, *made[0].RecurringID)
		return nil
	}))

	// The scheduler sees every shop's due schedules.
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), gdb, func(ctx context.Context) error {
		due, err := repo.ListDue(ctx, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		assert.Empty(t, due, "next is 1 January")
		due, err = repo.ListDue(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		require.Len(t, due, 1)
		assert.Equal(t, rec.ID, due[0].ID)
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.Delete(ctx, rec.ID))
		_, err := repo.Get(ctx, rec.ID)
		assert.ErrorIs(t, err, invoices.ErrRecurringNotFound)
		made, err := invoiceRepo.List(ctx, invoices.Filter{Status: invoices.Draft})
		require.NoError(t, err)
		require.Len(t, made, 1, "its invoices stay")
		assert.Nil(t, made[0].RecurringID)
		return nil
	}))
}
