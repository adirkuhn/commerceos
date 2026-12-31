package integrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type fakeWebhookRemoval struct {
	err  error
	conn []string
}

func (f *fakeWebhookRemoval) Unregister(_ context.Context, id string) error {
	f.conn = append(f.conn, id)
	return f.err
}

func TestDisconnect_removesThePaymentWebhookAndStillDisconnectsWhenThatFails(t *testing.T) {
	for _, removeErr := range []error{nil, errors.New("provider down")} {
		var updated *integrationsDomain.Connection
		repo := &mocks.ConnectionRepo{
			FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) {
				return &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderStripe, Status: integrationsDomain.StatusConnected}, nil
			},
			UpdateFn: func(_ context.Context, c *integrationsDomain.Connection) error {
				updated = c
				return nil
			},
		}
		removal := &fakeWebhookRemoval{err: removeErr}
		uc := appintegrations.NewDisconnectConnectionUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).WithWebhookRemoval(removal)

		require.NoError(t, uc.Execute(context.Background(), "conn-1"))
		assert.Equal(t, []string{"conn-1"}, removal.conn)
		require.NotNil(t, updated)
		assert.NotEqual(t, integrationsDomain.StatusConnected, updated.Status)
	}
}
