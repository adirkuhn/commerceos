package banking_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

const appID = "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f"

func rsaPEM(t *testing.T, bits int, pkcs8 bool) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	require.NoError(t, err)
	if pkcs8 {
		der, err := x509.MarshalPKCS8PrivateKey(key)
		require.NoError(t, err)
		return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func TestConnectionSettings_OffByDefault(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")

	assert.False(t, s.Enabled)
	assert.False(t, s.ReadyForEnableBanking())
	assert.Nil(t, s.EnableBankingKeySetAt)
}

func TestConnectionSettings_Update(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")

	require.NoError(t, s.Update(true, "  "+appID+" ", 30, now))

	assert.True(t, s.Enabled)
	assert.Equal(t, appID, s.EnableBankingAppID)
	assert.Equal(t, now, s.UpdatedAt)
	assert.False(t, s.ReadyForEnableBanking(), "no key yet")
}

func TestConnectionSettings_Update_AppIDMayBeEmpty(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")

	require.NoError(t, s.Update(true, "", 30, now))
	assert.Equal(t, "", s.EnableBankingAppID)
}

func TestConnectionSettings_Update_RefusesABadAppID(t *testing.T) {
	for _, id := range []string{"not-an-id", strings.Repeat("a", 101), "0b1f6c1e2f0a4c559a7e3d1c2b4a5e6f-x"} {
		s := banking.DefaultConnectionSettings("t1")
		assert.ErrorIs(t, s.Update(true, id, 30, now), banking.ErrConnectionAppID, id)
	}
}

func TestConnectionSettings_KeyMakesReadyForEnableBanking(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")
	require.NoError(t, s.Update(true, appID, 30, now))

	s.SetEnableBankingKey("sealed", now)

	assert.True(t, s.ReadyForEnableBanking())
	require.NotNil(t, s.EnableBankingKeySetAt)
	assert.Equal(t, now, *s.EnableBankingKeySetAt)

	s.RemoveEnableBankingKey(now)
	assert.False(t, s.ReadyForEnableBanking())
	assert.Equal(t, "", s.EnableBankingKeyEncrypted)
	assert.Nil(t, s.EnableBankingKeySetAt)
}

func TestConnectionSettings_ReadyNeedsTheAppID(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")
	s.SetEnableBankingKey("sealed", now)

	assert.False(t, s.ReadyForEnableBanking())
}

func TestKeyFingerprint_RSAKeys(t *testing.T) {
	for _, pkcs8 := range []bool{false, true} {
		key := rsaPEM(t, 2048, pkcs8)

		fp, err := banking.KeyFingerprint(key)

		require.NoError(t, err)
		assert.Regexp(t, `^([0-9a-f]{2}:){15}[0-9a-f]{2}$`, fp)
		again, err := banking.KeyFingerprint(key)
		require.NoError(t, err)
		assert.Equal(t, fp, again, "the same key, the same fingerprint")
	}
}

func TestKeyFingerprint_Refused(t *testing.T) {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ecDER, err := x509.MarshalPKCS8PrivateKey(ec)
	require.NoError(t, err)
	pub, err := x509.MarshalPKIXPublicKey(&ec.PublicKey)
	require.NoError(t, err)

	for name, key := range map[string]string{
		"empty":      "",
		"not PEM":    "hello",
		"EC key":     string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ecDER})),
		"public key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub})),
		"short RSA":  rsaPEM(t, 1024, false),
		"too long":   strings.Repeat("x", 20000),
	} {
		_, err := banking.KeyFingerprint(key)
		assert.ErrorIs(t, err, banking.ErrConnectionKeyInvalid, name)
	}
}

func TestConnectionSettings_RevolutDrafts(t *testing.T) {
	s := banking.DefaultConnectionSettings("t1")
	if s.RevolutDrafts || s.RevolutDraftsAccountID != "" {
		t.Fatalf("drafts are off by default: %+v", s)
	}
	later := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	s.SetRevolutDrafts(true, " acc-1 ", later)

	if !s.RevolutDrafts || s.RevolutDraftsAccountID != "acc-1" || !s.UpdatedAt.Equal(later) {
		t.Errorf("settings = %+v", s)
	}
	s.SetRevolutDrafts(false, "", later)
	if s.RevolutDrafts || s.RevolutDraftsAccountID != "" {
		t.Errorf("settings = %+v", s)
	}
}
