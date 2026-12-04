// Package bankfeeds builds the installation's live bank connection setup
// from its configuration: Enable Banking (PSD2) when an application is set
// up, Revolut Business keys always -- both only when switched on.
package bankfeeds

import (
	"context"
	"strings"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/infrastructure/enablebanking"
	"github.com/adirkuhn/commerceos/infrastructure/revolutbusiness"
	"github.com/adirkuhn/commerceos/internal/config"
)

// CallbackPath is the frontend page a bank sends the user back to.
const CallbackPath = "/bank/connections/callback"

// FromConfig is the setup the API and the scheduler share.
func FromConfig(cfg config.Config) appbanking.Feeds {
	f := appbanking.Feeds{
		Enabled:     cfg.BankConnectionsEnabled,
		Secret:      cfg.IntegrationsEncryptionSecret,
		RedirectURL: strings.TrimRight(cfg.FrontendBaseURL, "/") + CallbackPath,
	}
	if !f.Enabled {
		return f
	}
	f.Keys = revolutbusiness.Link{}
	if cfg.EnableBankingAppID != "" && strings.TrimSpace(cfg.EnableBankingKeyPEM) != "" {
		eb := enablebanking.Config{Enabled: true, ApplicationID: cfg.EnableBankingAppID, PrivateKeyPEM: cfg.EnableBankingKeyPEM}
		p := &enablebanking.Provider{Config: func(context.Context) (enablebanking.Config, error) { return eb, nil }}
		f.Consent = func(ctx context.Context) (bankfeed.ConsentLink, error) { return p.Link(ctx) }
	}
	return f
}
