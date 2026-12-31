package integrations_test

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// twoTxDB: the use case reads in one transaction, calls the provider, then
// writes in a second.
func twoTxDB(t *testing.T) *gorm.DB {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	for range 2 {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return gormDB
}

type fakeRegistrar struct {
	secret       string
	err          error
	registered   []string
	unregistered []string
}

func (f *fakeRegistrar) Register(_ context.Context, url string) (string, error) {
	f.registered = append(f.registered, url)
	return f.secret, f.err
}

func (f *fakeRegistrar) Unregister(_ context.Context, url string) error {
	f.unregistered = append(f.unregistered, url)
	return f.err
}

type fakeRegistrars struct {
	reg      *fakeRegistrar
	provider integrationsDomain.Provider
	key      string
}

func (f *fakeRegistrars) NewPaymentWebhookRegistrar(p integrationsDomain.Provider, key string) (integrationsDomain.PaymentWebhookRegistrar, error) {
	f.provider, f.key = p, key
	if p != integrationsDomain.ProviderStripe && p != integrationsDomain.ProviderRevolut {
		return nil, integrationsDomain.ErrPaymentWebhookUnsupported
	}
	return f.reg, nil
}

func paymentConn(t *testing.T, p integrationsDomain.Provider) *integrationsDomain.Connection {
	t.Helper()
	key, err := crypto.Encrypt(testWebhookEncryptionSecret, "sk_test_key")
	require.NoError(t, err)
	return &integrationsDomain.Connection{ID: "conn-1", TenantID: "tenant-1", Provider: p, ConsumerSecretEncrypted: key}
}

func connRepoFor(conn *integrationsDomain.Connection, updated **integrationsDomain.Connection) *mocks.ConnectionRepo {
	return &mocks.ConnectionRepo{
		FindByIDFn: func(_ context.Context, _ string) (*integrationsDomain.Connection, error) {
			c := *conn
			return &c, nil
		},
		UpdateFn: func(_ context.Context, c *integrationsDomain.Connection) error {
			*updated = c
			return nil
		},
	}
}

func TestRegisterPaymentWebhook_savesTheSecretTheProviderReturns(t *testing.T) {
	for _, p := range []integrationsDomain.Provider{integrationsDomain.ProviderStripe, integrationsDomain.ProviderRevolut} {
		t.Run(string(p), func(t *testing.T) {
			var updated *integrationsDomain.Connection
			reg := &fakeRegistrar{secret: "whsec_from_provider"}
			regs := &fakeRegistrars{reg: reg}
			outbox := &eventrecordtest.Outbox{}
			uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, p), &updated),
				regs, testWebhookEncryptionSecret, "https://api.example.test", outbox)

			require.NoError(t, uc.Execute(context.Background(), "conn-1"))

			assert.Equal(t, p, regs.provider)
			assert.Equal(t, "sk_test_key", regs.key, "the connection's own key")
			assert.Equal(t, []string{"https://api.example.test/api/v1/webhooks/v1/tenant-1/" + string(p)}, reg.registered)
			require.NotNil(t, updated)
			secret, err := crypto.Decrypt(testWebhookEncryptionSecret, updated.WebhookSecretEncrypted)
			require.NoError(t, err)
			assert.Equal(t, "whsec_from_provider", secret)
			ev, err := outbox.Only()
			require.NoError(t, err)
			assert.Equal(t, events.ConnectionWebhookRegistered.Subject, ev.Subject)
			assert.Equal(t, string(p), ev.Data()["provider"])
		})
	}
}

func TestRegisterPaymentWebhook_aRefusalLeavesTheConnectionAlone(t *testing.T) {
	var updated *integrationsDomain.Connection
	reg := &fakeRegistrar{err: integrationsDomain.ErrPaymentWebhookPermission}
	outbox := &eventrecordtest.Outbox{}
	uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, integrationsDomain.ProviderStripe), &updated),
		&fakeRegistrars{reg: reg}, testWebhookEncryptionSecret, "https://api.example.test", outbox)

	err := uc.Execute(context.Background(), "conn-1")

	require.ErrorIs(t, err, integrationsDomain.ErrPaymentWebhookPermission)
	assert.Nil(t, updated)
	assert.Empty(t, outbox.Events)
}

func TestRegisterPaymentWebhook_onlyForPaymentProviders(t *testing.T) {
	var updated *integrationsDomain.Connection
	reg := &fakeRegistrar{secret: "x"}
	uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, integrationsDomain.ProviderWooCommerce), &updated),
		&fakeRegistrars{reg: reg}, testWebhookEncryptionSecret, "https://api.example.test", &eventrecordtest.Outbox{})

	err := uc.Execute(context.Background(), "conn-1")

	require.ErrorIs(t, err, integrationsDomain.ErrPaymentWebhookUnsupported)
	assert.Empty(t, reg.registered)
}

func TestRegisterPaymentWebhook_aMissingConnection(t *testing.T) {
	repo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) {
		return nil, integrationsDomain.ErrConnectionNotFound
	}}
	uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), repo, &fakeRegistrars{reg: &fakeRegistrar{}},
		testWebhookEncryptionSecret, "https://api.example.test", &eventrecordtest.Outbox{})

	require.ErrorIs(t, uc.Execute(context.Background(), "conn-1"), integrationsDomain.ErrConnectionNotFound)
}

func TestUnregisterPaymentWebhook_removesTheEndpoint(t *testing.T) {
	reg := &fakeRegistrar{}
	outbox := &eventrecordtest.Outbox{}
	var updated *integrationsDomain.Connection
	uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, integrationsDomain.ProviderRevolut), &updated),
		&fakeRegistrars{reg: reg}, testWebhookEncryptionSecret, "https://api.example.test", outbox)

	require.NoError(t, uc.Unregister(context.Background(), "conn-1"))

	assert.Equal(t, []string{"https://api.example.test/api/v1/webhooks/v1/tenant-1/revolut"}, reg.unregistered)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.ConnectionWebhookUnregistered.Subject, ev.Subject)
}

func TestUnregisterPaymentWebhook_skipsOtherProvidersAndReportsFailures(t *testing.T) {
	var updated *integrationsDomain.Connection
	reg := &fakeRegistrar{}
	uc := appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, integrationsDomain.ProviderBol), &updated),
		&fakeRegistrars{reg: reg}, testWebhookEncryptionSecret, "https://api.example.test", &eventrecordtest.Outbox{})
	require.NoError(t, uc.Unregister(context.Background(), "conn-1"))
	assert.Empty(t, reg.unregistered)

	failing := &fakeRegistrar{err: errors.New("provider down")}
	uc = appintegrations.NewRegisterPaymentWebhookUseCase(twoTxDB(t), connRepoFor(paymentConn(t, integrationsDomain.ProviderStripe), &updated),
		&fakeRegistrars{reg: failing}, testWebhookEncryptionSecret, "https://api.example.test", &eventrecordtest.Outbox{})
	require.Error(t, uc.Unregister(context.Background(), "conn-1"))
}
