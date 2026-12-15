package enablebanking

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

// Config is the installation's Enable Banking setup, which an
// administrator can change at any time. Bank links stay off until Enabled.
type Config struct {
	Enabled       bool
	ApplicationID string
	// PrivateKeyPEM is the application's RSA key, PKCS#1 or PKCS#8.
	PrivateKeyPEM string
}

// Provider makes links from the current configuration.
type Provider struct {
	// Config reads the current configuration (decrypted).
	Config func(ctx context.Context) (Config, error)
	HTTP   *http.Client
	// BaseURL is Enable Banking's API; empty is DefaultBaseURL.
	BaseURL string
	Now     func() time.Time
}

// Link returns a consent link for the configured application:
// bankfeed.ErrOff while bank links are switched off,
// bankfeed.ErrNotConfigured without a usable application id and key.
func (p *Provider) Link(ctx context.Context) (bankfeed.ConsentLink, error) {
	cfg, err := p.Config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, bankfeed.ErrOff
	}
	c, err := p.client(cfg)
	if err != nil {
		return nil, err
	}
	return link{c}, nil
}

// Check lists the Dutch banks with the configured application, also while
// bank links are off, so an administrator can see the setup works.
func (p *Provider) Check(ctx context.Context) error {
	cfg, err := p.Config(ctx)
	if err != nil {
		return err
	}
	c, err := p.client(cfg)
	if err != nil {
		return err
	}
	_, err = c.Banks(ctx, "NL")
	return feedError(err)
}

func (p *Provider) client(cfg Config) (*Client, error) {
	if cfg.ApplicationID == "" || cfg.PrivateKeyPEM == "" {
		return nil, bankfeed.ErrNotConfigured
	}
	key, err := ParseRSAKey(cfg.PrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", bankfeed.ErrNotConfigured, err)
	}
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	httpClient := p.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	now := p.Now
	if now == nil {
		now = time.Now
	}
	return &Client{BaseURL: base, ApplicationID: cfg.ApplicationID, Key: key, HTTP: httpClient, Now: now}, nil
}

var errNotRSA = errors.New("not a PEM-encoded RSA private key")

// ParseRSAKey reads a PEM-encoded RSA private key, PKCS#1 or PKCS#8.
func ParseRSAKey(s string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(s))
	if block == nil {
		return nil, errNotRSA
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errNotRSA
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errNotRSA
	}
	return key, nil
}

// link adapts a Client to bankfeed.ConsentLink.
type link struct{ c *Client }

// feedError tells the caller what an error means for the link.
func feedError(err error) error {
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, ErrExpired):
		return fmt.Errorf("%w (%v)", bankfeed.ErrExpired, err)
	case errors.Is(err, ErrRateLimited):
		return fmt.Errorf("%w (%v)", bankfeed.ErrRateLimited, err)
	}
	return fmt.Errorf("%w: %v", bankfeed.ErrFailed, err)
}

func (l link) Banks(ctx context.Context, country string) ([]bankfeed.Bank, error) {
	banks, err := l.c.Banks(ctx, country)
	if err != nil {
		return nil, feedError(err)
	}
	out := make([]bankfeed.Bank, 0, len(banks))
	for _, b := range banks {
		out = append(out, bankfeed.Bank{Name: b.Name, Country: b.Country, Logo: b.Logo, MaxConsent: b.MaxConsent})
	}
	return out, nil
}

func (l link) Authorize(ctx context.Context, a bankfeed.Authorization) (string, error) {
	url, err := l.c.Authorize(ctx, Authorization{Bank: a.Bank, Country: a.Country, State: a.State, RedirectURL: a.RedirectURL, ValidUntil: a.ValidUntil})
	return url, feedError(err)
}

func (l link) Session(ctx context.Context, code string) (bankfeed.Session, error) {
	s, err := l.c.Session(ctx, code)
	if err != nil {
		return bankfeed.Session{}, feedError(err)
	}
	out := bankfeed.Session{ID: s.ID, ValidUntil: s.ValidUntil}
	for _, a := range s.Accounts {
		out.Accounts = append(out.Accounts, bankfeed.Account{ExternalID: a.UID, IBAN: a.IBAN, Currency: a.Currency, Name: a.Name})
	}
	return out, nil
}

func (l link) Transactions(ctx context.Context, accountID string, since time.Time) ([]bankfeed.Transaction, error) {
	txs, err := l.c.Transactions(ctx, accountID, since)
	return txs, feedError(err)
}

func (l link) Balance(ctx context.Context, accountID string) (bankfeed.Balance, bool, error) {
	b, ok, err := l.c.Balance(ctx, accountID)
	return b, ok, feedError(err)
}

func (l link) Close(ctx context.Context, sessionID string) error {
	return feedError(l.c.Close(ctx, sessionID))
}
