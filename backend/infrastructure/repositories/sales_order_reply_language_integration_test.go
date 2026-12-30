//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #386: the language of one order, and of a customer's latest order that
// has one (an order without a language is passed over), for the replies
// about their WhatsApp number.
func TestSalesOrderRepo_Integration_ReplyLanguages(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewSalesOrderRepo(db)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)

	var ana, bea, first, latest string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		customers := repositories.NewCustomerRepo(db)
		for _, id := range []*string{&ana, &bea} {
			c := &customersDomain.Customer{TenantID: tenant.IDFromContext(ctx), FirstName: "X", DateCreated: time.Now(), DateModified: time.Now()}
			if err := customers.Create(ctx, c); err != nil {
				return err
			}
			*id = c.ID
		}
		order := func(customer string, lang locale.Locale, at time.Time) (string, error) {
			o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR", CustomerID: &customer,
				Status: omsDomain.SalesOrderStatusProcessing, Language: lang, OccurredAt: at, CreatedAt: at}
			err := repo.Create(ctx, &o)
			return o.ID, err
		}
		now := time.Now()
		var err error
		if first, err = order(ana, locale.Dutch, now.Add(-48*time.Hour)); err != nil {
			return err
		}
		if latest, err = order(ana, locale.Portuguese, now.Add(-24*time.Hour)); err != nil {
			return err
		}
		_, err = order(ana, "", now) // newest, language unknown
		return err
	}))

	read := func(fn func(ctx context.Context) (string, error)) string {
		var got string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			got, err = fn(ctx)
			return err
		}))
		return got
	}
	assert.Equal(t, "nl", read(func(ctx context.Context) (string, error) { return repo.OrderLanguage(ctx, first) }))
	assert.Equal(t, "pt-BR", read(func(ctx context.Context) (string, error) { return repo.OrderLanguage(ctx, latest) }))
	assert.Equal(t, "", read(func(ctx context.Context) (string, error) { return repo.OrderLanguage(ctx, idgen.NewV4()) }), "no such order")
	assert.Equal(t, "pt-BR", read(func(ctx context.Context) (string, error) { return repo.LatestOrderLanguage(ctx, ana) }))
	assert.Equal(t, "", read(func(ctx context.Context) (string, error) { return repo.LatestOrderLanguage(ctx, bea) }), "no orders")

	langs := repositories.NewReplyLanguages(db)
	assert.Equal(t, "", read(langs.ShopLanguage), "never set")
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewTenantSettingsRepo(db).Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tenant.IDFromContext(ctx), Language: locale.Portuguese})
	}))
	assert.Equal(t, "pt-BR", read(langs.ShopLanguage))
}
