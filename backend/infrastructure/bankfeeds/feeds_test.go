package bankfeeds_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/infrastructure/bankfeeds"
)

func TestNew_OffersBothWaysAndTheCallback(t *testing.T) {
	f := bankfeeds.New("secret", "https://app.example.com/")

	assert.NotNil(t, f.Consent)
	assert.NotNil(t, f.Check)
	assert.NotNil(t, f.Keys)
	assert.Equal(t, "secret", f.Secret)
	assert.Equal(t, "https://app.example.com/bank/connections/callback", f.RedirectURL)
}

func TestNew_ConsentUsesTheShopsApplication(t *testing.T) {
	f := bankfeeds.New("secret", "https://app.example.com")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))

	l, err := f.Consent(context.Background(), appbanking.EnableBankingApp{AppID: "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f", KeyPEM: keyPEM})
	require.NoError(t, err)
	assert.NotNil(t, l)

	_, err = f.Consent(context.Background(), appbanking.EnableBankingApp{AppID: "x", KeyPEM: "not a key"})
	assert.ErrorIs(t, err, bankfeed.ErrNotConfigured)
	assert.ErrorIs(t, f.Check(context.Background(), appbanking.EnableBankingApp{}), bankfeed.ErrNotConfigured)
}
