package crypto_test

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/crypto"
)

func TestNewSigningKey_IsAnEd25519PKCS8PEM(t *testing.T) {
	priv, err := crypto.NewSigningKey()
	require.NoError(t, err)

	block, _ := pem.Decode([]byte(priv))
	require.NotNil(t, block)
	assert.Equal(t, "PRIVATE KEY", block.Type)
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	require.NoError(t, err)
	assert.IsType(t, ed25519.PrivateKey{}, key)

	other, err := crypto.NewSigningKey()
	require.NoError(t, err)
	assert.NotEqual(t, priv, other)
}

func TestSigningPublicKey_IsDerivedFromThePrivateKey(t *testing.T) {
	priv, err := crypto.NewSigningKey()
	require.NoError(t, err)

	pub, err := crypto.SigningPublicKey(priv)
	require.NoError(t, err)

	block, _ := pem.Decode([]byte(pub))
	require.NotNil(t, block)
	assert.Equal(t, "PUBLIC KEY", block.Type)
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	require.NoError(t, err)
	signer, err := crypto.ParseSigningKey(priv)
	require.NoError(t, err)
	assert.True(t, ed25519.Verify(key.(ed25519.PublicKey), []byte("m"), ed25519.Sign(signer, []byte("m"))))
}

func TestParseSigningKey_RefusesOtherKeys(t *testing.T) {
	for _, in := range []string{"", "not a key", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"} {
		_, err := crypto.ParseSigningKey(in)
		assert.Error(t, err, in)
		_, err = crypto.SigningPublicKey(in)
		assert.Error(t, err, in)
	}
}
