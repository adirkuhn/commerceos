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

// #379: a connection's WhatsApp assistant is off until the shop switches
// it on (the column's default covers the connections that already exist).
func TestConnectionRepo_Integration_WhatsAppAssistantOffByDefault(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewConnectionRepo(db)
	now := time.Now()
	conn := &integrationsDomain.Connection{
		Provider: integrationsDomain.ProviderWhatsApp, StoreURL: "https://evo.example.com", ConsumerKey: "shop",
		ConsumerSecretEncrypted: "enc", Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		conn.TenantID = tenant.IDFromContext(ctx)
		return repo.Create(ctx, conn)
	}))

	read := func() *integrationsDomain.Connection {
		var got *integrationsDomain.Connection
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			got, err = repo.FindByID(ctx, conn.ID)
			return err
		}))
		return got
	}
	assert.False(t, read().WhatsAppAssistantEnabled)

	var def string
	require.NoError(t, db.Raw(`SELECT column_default FROM information_schema.columns
		WHERE table_name = 'integration_connections' AND column_name = 'whatsapp_assistant_enabled'`).Scan(&def).Error)
	assert.Equal(t, "false", def, "existing rows get false too")

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c, err := repo.FindByID(ctx, conn.ID)
		if err != nil {
			return err
		}
		c.WhatsAppAssistantEnabled = true
		return repo.Update(ctx, c)
	}))
	assert.True(t, read().WhatsAppAssistantEnabled)
}
