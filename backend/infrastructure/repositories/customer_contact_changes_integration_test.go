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

// #344: a customer's tracking choice and confirmed number are kept, and
// every contact change is listed newest first.
func TestCustomerContactPreferences_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	customers := repositories.NewCustomerRepo(db)
	changes := repositories.NewCustomerContactChangeRepo()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", PhoneE164: "31612345678", DateCreated: now, DateModified: now}
		require.NoError(t, customers.Create(ctx, c))
		got, err := customers.FindByID(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, customersDomain.TrackingEmail, got.Tracking(), "no choice yet")
		assert.Nil(t, got.PhoneConfirmedAt)

		got.TrackingChannel, got.PhoneConfirmedAt = customersDomain.TrackingWhatsApp, &now
		require.NoError(t, customers.Update(ctx, got))
		got, err = customers.FindByID(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, customersDomain.TrackingWhatsApp, got.TrackingChannel)
		require.NotNil(t, got.PhoneConfirmedAt)
		assert.True(t, got.PhoneConfirmed())

		require.NoError(t, changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldTrackingChannel,
			OldValue: "", NewValue: "both", Actor: "user-1", CreatedAt: now.Add(-time.Hour)}))
		require.NoError(t, changes.Add(ctx, &customersDomain.ContactChange{CustomerID: c.ID, Field: customersDomain.ContactFieldTrackingChannel,
			OldValue: "both", NewValue: "whatsapp", Actor: "user-2", CreatedAt: now}))
		list, err := changes.ListByCustomer(ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, "whatsapp", list[0].NewValue, "newest first")
		assert.Equal(t, "both", list[0].OldValue)
		assert.Equal(t, "user-2", list[0].Actor)
		assert.Equal(t, tenantID, list[1].TenantID)
		return nil
	}))
}
