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
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #344: codes are kept by hash, their tries saved, and counted per number
// and per customer for the rate limit.
func TestCustomerPhoneVerifications_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	customers := repositories.NewCustomerRepo(db)
	repo := repositories.NewCustomerPhoneVerificationRepo()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", DateCreated: now, DateModified: now}
		b := &customersDomain.Customer{TenantID: tenantID, FirstName: "Bia", DateCreated: now, DateModified: now}
		require.NoError(t, customers.Create(ctx, a))
		require.NoError(t, customers.Create(ctx, b))

		v, code, err := customersDomain.NewPhoneVerification(a.ID, "31612345678", now.Add(-2*time.Hour))
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &v), "an old one, outside the window")
		for _, c := range []struct{ customer, phone string }{{a.ID, "31612345678"}, {a.ID, "31699999999"}, {b.ID, "31612345678"}} {
			x, _, err := customersDomain.NewPhoneVerification(c.customer, c.phone, now)
			require.NoError(t, err)
			require.NoError(t, repo.Create(ctx, &x))
		}
		toNumber, forCustomer, err := repo.CountSince(ctx, "31612345678", a.ID, now.Add(-time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 2, toNumber, "to the number, whoever asked")
		assert.Equal(t, 2, forCustomer, "for the customer, whatever number")

		got, err := repo.FindByID(ctx, v.ID)
		require.NoError(t, err)
		require.ErrorIs(t, got.Confirm("x", now.Add(-2*time.Hour)), customersDomain.ErrPhoneCodeWrong)
		require.NoError(t, got.Confirm(code, now.Add(-2*time.Hour)))
		require.NoError(t, repo.Save(ctx, got))
		got, err = repo.FindByID(ctx, v.ID)
		require.NoError(t, err)
		assert.Equal(t, 2, got.Attempts)
		assert.NotNil(t, got.ConfirmedAt)

		link, token, err := customersDomain.NewPhoneLink(a.ID, now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &link))
		toNumber, forCustomer, err = repo.CountSince(ctx, "31612345678", a.ID, now.Add(-time.Hour))
		require.NoError(t, err)
		assert.Equal(t, [2]int{2, 2}, [2]int{toNumber, forCustomer}, "links are not codes sent")
		found, err := repo.FindLink(ctx, customersDomain.HashPhoneLinkToken(token))
		require.NoError(t, err)
		assert.Equal(t, link.ID, found.ID)
		require.NoError(t, found.ConfirmFrom("31677777777", now))
		require.NoError(t, repo.Save(ctx, found))
		found, err = repo.FindByID(ctx, link.ID)
		require.NoError(t, err)
		assert.Equal(t, "31677777777", found.PhoneE164, "the sender's number is kept")
		_, err = repo.FindLink(ctx, customersDomain.HashPhoneLinkToken("ZZZZZZZZ"))
		assert.ErrorIs(t, err, customersDomain.ErrPhoneVerificationNotFound)

		_, err = repo.FindByID(ctx, "00000000-0000-0000-0000-000000000000")
		assert.ErrorIs(t, err, customersDomain.ErrPhoneVerificationNotFound)
		return nil
	}))
}

// #374: a link keeps the tracking channel it sets on confirmation, and the
// links made for a customer are counted for its limit (codes are not).
func TestCustomerPhoneVerifications_Integration_links(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	customers := repositories.NewCustomerRepo(db)
	repo := repositories.NewCustomerPhoneVerificationRepo()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", DateCreated: now, DateModified: now}
		b := &customersDomain.Customer{TenantID: tenantID, FirstName: "Bia", DateCreated: now, DateModified: now}
		require.NoError(t, customers.Create(ctx, a))
		require.NoError(t, customers.Create(ctx, b))

		old, _, err := customersDomain.NewPhoneLink(a.ID, now.Add(-2*time.Hour))
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &old), "outside the window")
		for _, id := range []string{a.ID, a.ID, b.ID} {
			l, _, err := customersDomain.NewPhoneLink(id, now)
			require.NoError(t, err)
			require.NoError(t, repo.Create(ctx, &l))
		}
		code, _, err := customersDomain.NewPhoneVerification(a.ID, "31612345678", now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &code))

		n, err := repo.CountLinksSince(ctx, a.ID, now.Add(-time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 2, n)

		link, token, err := customersDomain.NewPhoneLink(b.ID, now)
		require.NoError(t, err)
		link.TrackingChannel = customersDomain.TrackingBoth
		order := idgen.NewV4()
		link.SalesOrderID = &order // #386: the order it was asked for with
		require.NoError(t, repo.Create(ctx, &link))
		found, err := repo.FindLink(ctx, customersDomain.HashPhoneLinkToken(token))
		require.NoError(t, err)
		assert.Equal(t, customersDomain.TrackingBoth, found.TrackingChannel)
		require.NotNil(t, found.SalesOrderID)
		assert.Equal(t, order, *found.SalesOrderID)
		got, err := repo.FindByID(ctx, old.ID)
		require.NoError(t, err)
		assert.Equal(t, customersDomain.TrackingChannel(""), got.TrackingChannel, "none set")
		assert.Nil(t, got.SalesOrderID, "none set")
		return nil
	}))
}
