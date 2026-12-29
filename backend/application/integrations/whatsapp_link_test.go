package integrations_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

type fakeReader struct {
	status      integrationsDomain.EvolutionStatus
	statusErr   error
	instance    *integrationsDomain.EvolutionInstance
	instanceErr error
}

func (r fakeReader) Status(context.Context) (integrationsDomain.EvolutionStatus, error) {
	return r.status, r.statusErr
}
func (r fakeReader) Instance(context.Context) (*integrationsDomain.EvolutionInstance, error) {
	return r.instance, r.instanceErr
}

type readerFactory struct {
	reader              fakeReader
	gotAPIKey, gotAdmin string
}

func (f *readerFactory) NewInstanceReader(_, _, apiKey, adminKey string) (integrationsDomain.EvolutionInstanceReader, error) {
	f.gotAPIKey, f.gotAdmin = apiKey, adminKey
	return f.reader, nil
}

func whatsAppConn(t *testing.T, saved *string, adminKey string) *integrationsDomain.Connection {
	t.Helper()
	enc, err := crypto.Encrypt(testEncryptionSecret, "instance-key")
	require.NoError(t, err)
	conn := &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderWhatsApp,
		StoreURL: "https://evo.example.com", ConsumerKey: "shop", ConsumerSecretEncrypted: enc, WhatsAppShopPhoneE164: saved}
	if adminKey != "" {
		conn.WhatsAppGatewayAdminKeyEncrypted, err = crypto.Encrypt(testEncryptionSecret, adminKey)
		require.NoError(t, err)
	}
	return conn
}

func str(s string) *string { return &s }

var linkedShop = fakeReader{
	status:   integrationsDomain.EvolutionStatus{Connected: true, LoggedIn: true},
	instance: &integrationsDomain.EvolutionInstance{Name: "shop", Jid: "31612345678:12@s.whatsapp.net", LoggedIn: true},
}

func TestGetWhatsAppLink_emptyFieldCanBeFilledFromTheLinkedNumber(t *testing.T) {
	f := &readerFactory{reader: linkedShop}
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t), shopNumberRepo(whatsAppConn(t, nil, "admin-key")), f, testEncryptionSecret)

	got, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Equal(t, integrationsDomain.WhatsAppLinkLinked, got.Link.State)
	assert.Equal(t, "31612345678", got.Link.LinkedNumber)
	assert.True(t, got.CanFill)
	assert.False(t, got.NumberDiffers)
	assert.True(t, got.AdminKeySet)
	assert.Equal(t, "instance-key", f.gotAPIKey)
	assert.Equal(t, "admin-key", f.gotAdmin)
}

// Reading never writes: a typed number is kept, and a different linked one
// is only reported.
func TestGetWhatsAppLink_aTypedNumberIsKeptAndADifferentOneReported(t *testing.T) {
	repo := shopNumberRepo(whatsAppConn(t, str("31699999999"), "admin-key"))
	repo.UpdateFn = func(context.Context, *integrationsDomain.Connection) error {
		t.Fatal("reading the link state must not write")
		return nil
	}
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t), repo, &readerFactory{reader: linkedShop}, testEncryptionSecret)

	got, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.False(t, got.CanFill)
	assert.True(t, got.NumberDiffers)
	assert.Equal(t, "31699999999", *got.SavedNumber)
}

func TestGetWhatsAppLink_withoutAnAdminKeyTheStateStillReads(t *testing.T) {
	f := &readerFactory{reader: fakeReader{status: integrationsDomain.EvolutionStatus{Connected: true}}}
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t), shopNumberRepo(whatsAppConn(t, nil, "")), f, testEncryptionSecret)

	got, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Equal(t, integrationsDomain.WhatsAppLinkWaitingQR, got.Link.State)
	assert.False(t, got.AdminKeySet)
	assert.Empty(t, f.gotAdmin)
}

// A gateway that does not answer is a state, not an error: the page shows
// it and the saved number stays.
func TestGetWhatsAppLink_anUnreachableGatewayIsAState(t *testing.T) {
	f := &readerFactory{reader: fakeReader{statusErr: errors.New("dial tcp: i/o timeout")}}
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t), shopNumberRepo(whatsAppConn(t, str("31699999999"), "")), f, testEncryptionSecret)

	got, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Equal(t, integrationsDomain.WhatsAppLinkUnreachable, got.Link.State)
	assert.Equal(t, "31699999999", *got.SavedNumber)
}

func TestGetWhatsAppLink_aRefusedAdminKeyIsReportedAndTheStateStillReads(t *testing.T) {
	f := &readerFactory{reader: fakeReader{status: integrationsDomain.EvolutionStatus{Connected: true, LoggedIn: true}, instanceErr: integrationsDomain.ErrEvolutionUnauthorized}}
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t), shopNumberRepo(whatsAppConn(t, nil, "wrong")), f, testEncryptionSecret)

	got, err := uc.Execute(context.Background(), "conn-1")

	require.NoError(t, err)
	assert.Equal(t, integrationsDomain.WhatsAppLinkLinked, got.Link.State)
	assert.True(t, got.AdminKeyRefused)
	assert.Empty(t, got.Link.LinkedNumber)
}

func TestGetWhatsAppLink_onlyAWhatsAppConnection(t *testing.T) {
	uc := appintegrations.NewGetWhatsAppLinkUseCase(newMockGormDB(t),
		shopNumberRepo(&integrationsDomain.Connection{Provider: integrationsDomain.ProviderWooCommerce}), &readerFactory{}, testEncryptionSecret)

	_, err := uc.Execute(context.Background(), "conn-1")

	assert.ErrorIs(t, err, integrationsDomain.ErrNotWhatsAppConnection)
}

func TestSetWhatsAppGatewayKey_storesItEncryptedAndRecordsNoValue(t *testing.T) {
	conn := whatsAppConn(t, nil, "")
	outbox := &eventrecordtest.Outbox{}
	uc := appintegrations.NewSetWhatsAppGatewayKeyUseCase(newMockGormDB(t), shopNumberRepo(conn), testEncryptionSecret, outbox)

	got, err := uc.Execute(context.Background(), "conn-1", "admin-secret-key")

	require.NoError(t, err)
	plain, err := crypto.Decrypt(testEncryptionSecret, got.WhatsAppGatewayAdminKeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "admin-secret-key", plain)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "integrations.connection.updated", ev.Subject)
	assert.False(t, strings.Contains(fmt.Sprint(ev.Payload), "admin-secret-key"), "the key never goes into an event")
}

func TestSetWhatsAppGatewayKey_emptyClearsIt(t *testing.T) {
	conn := whatsAppConn(t, nil, "admin-key")
	uc := appintegrations.NewSetWhatsAppGatewayKeyUseCase(newMockGormDB(t), shopNumberRepo(conn), testEncryptionSecret, &eventrecordtest.Outbox{})

	got, err := uc.Execute(context.Background(), "conn-1", "")

	require.NoError(t, err)
	assert.Empty(t, got.WhatsAppGatewayAdminKeyEncrypted)
}

func TestSetWhatsAppGatewayKey_onlyAWhatsAppConnection(t *testing.T) {
	uc := appintegrations.NewSetWhatsAppGatewayKeyUseCase(newMockGormDB(t),
		shopNumberRepo(&integrationsDomain.Connection{Provider: integrationsDomain.ProviderWooCommerce}), testEncryptionSecret, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), "conn-1", "k")

	assert.ErrorIs(t, err, integrationsDomain.ErrNotWhatsAppConnection)
}
