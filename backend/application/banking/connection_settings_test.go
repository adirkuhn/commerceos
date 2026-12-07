package banking_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func appKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// freshFeeds is a shop that never saved its settings.
func freshFeeds(t *testing.T) (*bankingapp.Service, feedDeps) {
	svc, fd := setupFeeds(t, false)
	delete(fd.settings.byTenant, tenantID)
	return svc, fd
}

func TestConnectionSettings_OffUntilTurnedOn(t *testing.T) {
	d, _ := freshFeeds(t)

	v, err := d.ConnectionSettings(adminCtx())

	require.NoError(t, err)
	assert.False(t, v.Enabled)
	assert.Equal(t, "", v.EnableBankingAppID)
	assert.Nil(t, v.KeySetAt)
	assert.Equal(t, "", v.KeyFingerprint)
	assert.Equal(t, "https://shop.example.com/bank/connections/callback", v.RedirectURL)
	assert.True(t, v.EnableBankingOffered)
	assert.True(t, v.RevolutOffered)
}

func TestConnectionSettings_TurnOnWithAnApplication(t *testing.T) {
	d, fd := freshFeeds(t)

	v, err := d.UpdateConnectionSettings(adminCtx(), true, ebAppID, 14)
	require.NoError(t, err)
	assert.True(t, v.Enabled)
	assert.Equal(t, ebAppID, v.EnableBankingAppID)
	assert.Equal(t, 14, v.CleanupAfterDays)

	key := appKeyPEM(t)
	v, err = d.SetEnableBankingKey(adminCtx(), key)
	require.NoError(t, err)
	require.NotNil(t, v.KeySetAt)
	want, err := banking.KeyFingerprint(key)
	require.NoError(t, err)
	assert.Equal(t, want, v.KeyFingerprint)

	stored := fd.settings.byTenant[tenantID]
	assert.NotContains(t, stored.EnableBankingKeyEncrypted, "PRIVATE KEY", "the key is sealed")
	plain, err := crypto.Decrypt(secret, stored.EnableBankingKeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, key, plain)

	_, err = d.Banks(adminCtx(), "NL")
	require.NoError(t, err, "consents can be asked for now")
	assert.Equal(t, key, fd.app.made[len(fd.app.made)-1].KeyPEM)

	subjects := fd.outbox.Subjects()
	require.Len(t, subjects, 2)
	for _, e := range fd.outbox.Events {
		assert.Contains(t, e.Subject, "bank.connection_settings.updated")
		text := fmt.Sprint(e.Payload)
		assert.NotContains(t, text, "PRIVATE KEY")
		assert.NotContains(t, text, ebAppID, "events carry no application id")
	}
	assert.Equal(t, "key_set", fd.outbox.Events[1].Payload["data"].(map[string]any)["change"])
}

func TestConnectionSettings_RefusesABadKeyOrAppID(t *testing.T) {
	d, fd := freshFeeds(t)

	_, err := d.SetEnableBankingKey(adminCtx(), "-----BEGIN NOTHING-----")
	assert.ErrorIs(t, err, banking.ErrConnectionKeyInvalid)
	_, err = d.UpdateConnectionSettings(adminCtx(), true, "my-app", 30)
	assert.ErrorIs(t, err, banking.ErrConnectionAppID)
	assert.Empty(t, fd.settings.byTenant)
	assert.Empty(t, fd.outbox.Events)
}

func TestConnectionSettings_RemoveKey(t *testing.T) {
	d, fd := setupFeeds(t, true)

	v, err := d.RemoveEnableBankingKey(adminCtx())

	require.NoError(t, err)
	assert.Nil(t, v.KeySetAt)
	assert.Equal(t, ebAppID, v.EnableBankingAppID, "the id stays")
	_, err = d.Banks(adminCtx(), "NL")
	assert.ErrorIs(t, err, banking.ErrConnectionNotSetUp)
	assert.Equal(t, "key_removed", fd.outbox.Events[0].Payload["data"].(map[string]any)["change"])
}

func TestConnectionSettings_KeyThatNoLongerOpensShowsNoFingerprint(t *testing.T) {
	d, _ := setupFeeds(t, true)

	v, err := d.ConnectionSettings(adminCtx())

	require.NoError(t, err)
	assert.NotNil(t, v.KeySetAt, "a key is set")
	assert.Equal(t, "", v.KeyFingerprint, "the stored test key is no RSA key")
}

func TestConnectionSettings_Check(t *testing.T) {
	d, fd := setupFeeds(t, false)

	require.NoError(t, d.CheckEnableBanking(adminCtx()), "an application can be tried while connections are off")
	require.Len(t, fd.app.checked, 1)
	assert.Equal(t, ebAppID, fd.app.checked[0].AppID)

	fd.app.err = fmt.Errorf("%w: 401 from Enable Banking", bankfeed.ErrFailed)
	assert.ErrorIs(t, d.CheckEnableBanking(adminCtx()), banking.ErrConnectionFailed)

	_, err := d.RemoveEnableBankingKey(adminCtx())
	require.NoError(t, err)
	assert.ErrorIs(t, d.CheckEnableBanking(adminCtx()), banking.ErrConnectionNotSetUp)
}

func TestConnectionSettings_OnlyOwnersAndAdmins(t *testing.T) {
	d, _ := setupFeeds(t, true)
	member := tenant.WithRole(shopCtx(), tenant.RoleCustomerUser)

	_, err := d.ConnectionSettings(member)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = d.UpdateConnectionSettings(member, false, "", 30)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = d.SetEnableBankingKey(member, appKeyPEM(t))
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	_, err = d.RemoveEnableBankingKey(member)
	assert.ErrorIs(t, err, banking.ErrConnectionForbidden)
	assert.ErrorIs(t, d.CheckEnableBanking(member), banking.ErrConnectionForbidden)
}
