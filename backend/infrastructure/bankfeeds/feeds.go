// Package bankfeeds builds what this installation can connect banks with:
// Enable Banking (PSD2) with each shop's own application, and Revolut
// Business keys. Each shop switches connections on in its settings.
package bankfeeds

import (
	"context"
	"strings"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/infrastructure/enablebanking"
	"github.com/adirkuhn/commerceos/infrastructure/revolutbusiness"
)

// CallbackPath is the frontend page a bank sends the user back to.
const CallbackPath = "/bank/connections/callback"

// New is the setup the API and the scheduler share. secret seals keys at
// rest; frontendBaseURL is where the callback page is served.
func New(secret, frontendBaseURL string) appbanking.Feeds {
	return appbanking.Feeds{
		Consent: func(ctx context.Context, app appbanking.EnableBankingApp) (bankfeed.ConsentLink, error) {
			return provider(app).Link(ctx)
		},
		Check: func(ctx context.Context, app appbanking.EnableBankingApp) error {
			return provider(app).Check(ctx)
		},
		Keys:        revolutbusiness.Link{},
		Drafts:      revolutbusiness.Link{},
		Secret:      secret,
		RedirectURL: strings.TrimRight(frontendBaseURL, "/") + CallbackPath,
	}
}

func provider(app appbanking.EnableBankingApp) *enablebanking.Provider {
	cfg := enablebanking.Config{Enabled: true, ApplicationID: app.AppID, PrivateKeyPEM: app.KeyPEM}
	return &enablebanking.Provider{Config: func(context.Context) (enablebanking.Config, error) { return cfg, nil }}
}
