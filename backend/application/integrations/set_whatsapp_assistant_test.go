package integrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// #379: the shop switches its WhatsApp assistant on or off; the change is
// recorded as a connection update.
func TestSetWhatsAppAssistant(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		conn := &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderWhatsApp, WhatsAppAssistantEnabled: !enabled}
		var updated *integrationsDomain.Connection
		repo := &mocks.ConnectionRepo{
			FindByIDFn: func(_ context.Context, id string) (*integrationsDomain.Connection, error) {
				require.Equal(t, "conn-1", id)
				return conn, nil
			},
			UpdateFn: func(_ context.Context, c *integrationsDomain.Connection) error { updated = c; return nil },
		}
		outbox := &eventrecordtest.Outbox{}

		got, err := appintegrations.NewSetWhatsAppAssistantUseCase(newMockGormDB(t), repo, outbox).Execute(context.Background(), "conn-1", enabled)

		require.NoError(t, err)
		assert.Equal(t, enabled, got.WhatsAppAssistantEnabled)
		assert.Equal(t, enabled, updated.WhatsAppAssistantEnabled)
		assert.Equal(t, []string{"integrations.connection.updated"}, outbox.Subjects())
	}
}

func TestSetWhatsAppAssistant_refusesOtherConnections(t *testing.T) {
	repo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) {
		return &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderWooCommerce}, nil
	}}
	_, err := appintegrations.NewSetWhatsAppAssistantUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).Execute(context.Background(), "conn-1", true)
	require.ErrorIs(t, err, integrationsDomain.ErrNotWhatsAppConnection)
}

func TestSetWhatsAppAssistant_notFound(t *testing.T) {
	repo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) {
		return nil, integrationsDomain.ErrConnectionNotFound
	}}
	_, err := appintegrations.NewSetWhatsAppAssistantUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).Execute(context.Background(), "conn-1", true)
	require.ErrorIs(t, err, integrationsDomain.ErrConnectionNotFound)
}
