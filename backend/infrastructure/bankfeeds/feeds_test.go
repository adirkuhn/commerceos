package bankfeeds_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/infrastructure/bankfeeds"
	"github.com/adirkuhn/commerceos/internal/config"
)

func TestFromConfig_OffByDefault(t *testing.T) {
	f := bankfeeds.FromConfig(config.Config{FrontendBaseURL: "https://app.example.com/", EnableBankingAppID: "app", EnableBankingKeyPEM: "pem"})

	assert.False(t, f.Enabled)
	assert.Nil(t, f.Consent, "no bank is reached while off")
	assert.Nil(t, f.Keys, "Revolut keys are off too")
	assert.Equal(t, "https://app.example.com/bank/connections/callback", f.RedirectURL)
}

func TestFromConfig_OnWithoutEnableBanking(t *testing.T) {
	f := bankfeeds.FromConfig(config.Config{BankConnectionsEnabled: true})

	assert.True(t, f.Enabled)
	assert.NotNil(t, f.Keys)
	assert.Nil(t, f.Consent, "without an application only Revolut can be connected")
}

func TestFromConfig_OnWithEnableBanking(t *testing.T) {
	f := bankfeeds.FromConfig(config.Config{BankConnectionsEnabled: true, EnableBankingAppID: "app", EnableBankingKeyPEM: "pem"})

	assert.NotNil(t, f.Consent)
}
