package integrations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakeWebhookRegistration struct {
	err  error
	conn []string
}

func (f *fakeWebhookRegistration) Execute(_ context.Context, connectionID string) error {
	f.conn = append(f.conn, connectionID)
	return f.err
}

func paymentConnectRepos() (*mocks.ConnectionRepo, *mocks.OutboxRepo) {
	return &mocks.ConnectionRepo{CreateFn: func(_ context.Context, c *integrationsDomain.Connection) error {
		c.ID = "conn-new"
		return nil
	}}, &mocks.OutboxRepo{EnqueueFn: func(context.Context, string, string, []byte, time.Time) error { return nil }}
}

// connectWith connects Stripe or Revolut with the webhook registration set,
// and returns whether the webhook was set up and the code when not.
func connectWith(t *testing.T, provider integrationsDomain.Provider, reg *fakeWebhookRegistration) (bool, string) {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), "tenant-1")
	conns, outbox := paymentConnectRepos()
	if provider == integrationsDomain.ProviderStripe {
		uc := appintegrations.NewConnectStripeUseCase(newMockGormDB(t), conns, outbox, testEncryptionSecret, "https://api.example.com").
			WithWebhookRegistration(reg)
		res, err := uc.Execute(ctx, appintegrations.ConnectStripeInput{SecretKey: "sk_test_secret"})
		require.NoError(t, err)
		return res.WebhookRegistered, res.WebhookErrorCode
	}
	uc := appintegrations.NewConnectRevolutUseCase(newMockGormDB(t), conns, outbox, testEncryptionSecret, "https://api.example.com").
		WithWebhookRegistration(reg)
	res, err := uc.Execute(ctx, appintegrations.ConnectRevolutInput{APIKey: "sk_revolut"})
	require.NoError(t, err)
	return res.WebhookRegistered, res.WebhookErrorCode
}

func TestConnectPaymentProvider_registersTheWebhook(t *testing.T) {
	for _, p := range []integrationsDomain.Provider{integrationsDomain.ProviderStripe, integrationsDomain.ProviderRevolut} {
		t.Run(string(p), func(t *testing.T) {
			reg := &fakeWebhookRegistration{}
			ok, code := connectWith(t, p, reg)
			assert.True(t, ok)
			assert.Empty(t, code)
			assert.Equal(t, []string{"conn-new"}, reg.conn)
		})
	}
}

func TestConnectPaymentProvider_aRefusedWebhookStillConnects(t *testing.T) {
	for _, p := range []integrationsDomain.Provider{integrationsDomain.ProviderStripe, integrationsDomain.ProviderRevolut} {
		t.Run(string(p), func(t *testing.T) {
			ok, code := connectWith(t, p, &fakeWebhookRegistration{err: integrationsDomain.ErrPaymentWebhookPermission})
			assert.False(t, ok)
			assert.Equal(t, "PAYMENT_WEBHOOK_PERMISSION", code)

			ok, code = connectWith(t, p, &fakeWebhookRegistration{err: errors.New("connection reset")})
			assert.False(t, ok)
			assert.Equal(t, "PAYMENT_WEBHOOK_FAILED", code, "an error without a code is the generic failure")
		})
	}
}
