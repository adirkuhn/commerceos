package integrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func shopNumberRepo(conn *integrationsDomain.Connection) *mocks.ConnectionRepo {
	return &mocks.ConnectionRepo{
		FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil },
		UpdateFn:   func(context.Context, *integrationsDomain.Connection) error { return nil },
	}
}

// #344: the shop's own WhatsApp number, the one customers confirm theirs with.
func TestSetWhatsAppShopNumber(t *testing.T) {
	conn := &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderWhatsApp}
	outbox := &eventrecordtest.Outbox{}
	got, err := appintegrations.NewSetWhatsAppShopNumberUseCase(newMockGormDB(t), shopNumberRepo(conn), outbox).Execute(context.Background(), "conn-1", "+31 20 123 4567")
	require.NoError(t, err)
	require.NotNil(t, got.WhatsAppShopPhoneE164)
	assert.Equal(t, "31201234567", *got.WhatsAppShopPhoneE164)
	assert.Equal(t, []string{"integrations.connection.updated"}, outbox.Subjects())

	got, err = appintegrations.NewSetWhatsAppShopNumberUseCase(newMockGormDB(t), shopNumberRepo(conn), &eventrecordtest.Outbox{}).Execute(context.Background(), "conn-1", "")
	require.NoError(t, err)
	assert.Nil(t, got.WhatsAppShopPhoneE164, "empty clears it")
}

func TestSetWhatsAppShopNumber_refusals(t *testing.T) {
	_, err := appintegrations.NewSetWhatsAppShopNumberUseCase(newMockGormDB(t), shopNumberRepo(&integrationsDomain.Connection{Provider: integrationsDomain.ProviderWhatsApp}), &eventrecordtest.Outbox{}).
		Execute(context.Background(), "conn-1", "020 1234567")
	assert.ErrorIs(t, err, customersDomain.ErrInvalidPhone)

	_, err = appintegrations.NewSetWhatsAppShopNumberUseCase(newMockGormDB(t), shopNumberRepo(&integrationsDomain.Connection{Provider: integrationsDomain.ProviderWooCommerce}), &eventrecordtest.Outbox{}).
		Execute(context.Background(), "conn-1", "+31201234567")
	assert.ErrorIs(t, err, integrationsDomain.ErrNotWhatsAppConnection)
}
