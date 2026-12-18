//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestCustomerRepo_Integration_InvoicingRoundTrips(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewCustomerRepo(db)
	term := 14
	c := &customersDomain.Customer{FirstName: "Jan", Invoicing: customersDomain.Invoicing{
		Attention: "Accounts", ReminderEmail: "pay@example.com", IBAN: "NL91ABNA0417164300",
		PaymentTermDays: &term, Language: "nl",
	}}

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c.TenantID, c.DateCreated, c.DateModified = tenant.IDFromContext(ctx), time.Now(), time.Now()
		require.NoError(t, repo.Create(ctx, c))
		found, err := repo.FindByID(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, c.Invoicing, found.Invoicing)

		// Updating can clear them again: no term means the shop's default.
		found.Invoicing = customersDomain.Invoicing{}
		require.NoError(t, repo.Update(ctx, found))
		again, err := repo.FindByID(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, customersDomain.Invoicing{}, again.Invoicing)
		return nil
	})
	require.NoError(t, err)
}
