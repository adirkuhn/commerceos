//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #368: the gateway admin key is saved, read back and removed on its own
// column, leaving the instance key and the shop number as they are.
func TestConnectionRepo_Integration_WhatsAppGatewayAdminKey(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewConnectionRepo(db)
	now := time.Now()
	number := "31612345678"
	conn := &integrationsDomain.Connection{
		Provider: integrationsDomain.ProviderWhatsApp, StoreURL: "https://evo.example.com", ConsumerKey: "shop",
		ConsumerSecretEncrypted: "enc-instance", WhatsAppShopPhoneE164: &number, Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		conn.TenantID = tenant.IDFromContext(ctx)
		return repo.Create(ctx, conn)
	}))

	setKey := func(key string) *integrationsDomain.Connection {
		var got *integrationsDomain.Connection
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			c, err := repo.FindByID(ctx, conn.ID)
			if err != nil {
				return err
			}
			c.WhatsAppGatewayAdminKeyEncrypted = key
			if err := repo.Update(ctx, c); err != nil {
				return err
			}
			got, err = repo.FindByID(ctx, conn.ID)
			return err
		}))
		return got
	}

	got := setKey("enc-admin")
	assert.Equal(t, "enc-admin", got.WhatsAppGatewayAdminKeyEncrypted)
	assert.Equal(t, "enc-instance", got.ConsumerSecretEncrypted)
	require.NotNil(t, got.WhatsAppShopPhoneE164)
	assert.Equal(t, number, *got.WhatsAppShopPhoneE164)

	assert.Empty(t, setKey("").WhatsAppGatewayAdminKeyEncrypted, "an empty key removes it")
}
