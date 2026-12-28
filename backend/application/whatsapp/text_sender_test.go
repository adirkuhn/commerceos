package whatsapp_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// #344: a one-time code goes through the shop's WhatsApp connection.
func TestTextSender(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	s := appwhatsapp.NewTextSender(newMockGormDB(t, 2), &fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client}, testEncryptionSecret)
	ok, err := s.Connected(context.Background())
	require.NoError(t, err)
	assert.True(t, ok)
	require.NoError(t, s.SendText(context.Background(), "31612345678", "Your code is 123456."))
	assert.Equal(t, "31612345678", client.sentTo)
	assert.Equal(t, "Your code is 123456.", client.sentBody)
}

func TestTextSender_notConnected(t *testing.T) {
	s := appwhatsapp.NewTextSender(newMockGormDB(t, 2), &fakeConnectionRepo{}, &fakeEvolutionAPIClientFactory{client: &fakeEvolutionAPIClient{}}, testEncryptionSecret)
	ok, err := s.Connected(context.Background())
	require.NoError(t, err)
	assert.False(t, ok)
	assert.ErrorIs(t, s.SendText(context.Background(), "31612345678", "x"), customersDomain.ErrWhatsAppNotConnected)
}

func TestTextSender_shopNumber(t *testing.T) {
	conn := whatsappConnection(t)
	s := appwhatsapp.NewTextSender(newMockGormDB(t, 1), &fakeConnectionRepo{conns: []integrationsDomain.Connection{conn}}, &fakeEvolutionAPIClientFactory{}, testEncryptionSecret)
	_, err := s.ShopNumber(context.Background())
	assert.ErrorIs(t, err, customersDomain.ErrWhatsAppShopNumberMissing)

	n := "31201234567"
	conn.WhatsAppShopPhoneE164 = &n
	s = appwhatsapp.NewTextSender(newMockGormDB(t, 1), &fakeConnectionRepo{conns: []integrationsDomain.Connection{conn}}, &fakeEvolutionAPIClientFactory{}, testEncryptionSecret)
	got, err := s.ShopNumber(context.Background())
	require.NoError(t, err)
	assert.Equal(t, n, got)
}
