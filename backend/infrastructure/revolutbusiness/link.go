package revolutbusiness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

// Link implements bankfeed.KeyLink for Revolut Business. Whether key links
// are switched on is the caller's check: Link itself only talks to Revolut.
type Link struct {
	// BaseURL is the Business API; empty is DefaultBaseURL.
	BaseURL string
	HTTP    *http.Client
}

func (l Link) client(key string) (*Client, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, bankfeed.ErrNotConfigured
	}
	return &Client{BaseURL: l.BaseURL, Key: key, HTTP: l.HTTP}, nil
}

// feedError tells the caller what an error means for the link: a rejected
// key has to be replaced, as an expired consent has to be renewed.
func feedError(err error) error {
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, ErrKeyRejected):
		return fmt.Errorf("%w (%v)", bankfeed.ErrExpired, err)
	case errors.Is(err, ErrRateLimited):
		return fmt.Errorf("%w (%v)", bankfeed.ErrRateLimited, err)
	}
	return fmt.Errorf("%w: %v", bankfeed.ErrFailed, err)
}

// Accounts lists the active accounts the key reads.
func (l Link) Accounts(ctx context.Context, key string) ([]bankfeed.Account, error) {
	c, err := l.client(key)
	if err != nil {
		return nil, err
	}
	accounts, err := c.Accounts(ctx)
	if err != nil {
		return nil, feedError(err)
	}
	out := make([]bankfeed.Account, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, bankfeed.Account{ExternalID: a.ID, IBAN: a.IBAN, Currency: a.Currency, Name: a.Name})
	}
	return out, nil
}

// Feed reads transactions with the key.
func (l Link) Feed(key string) bankfeed.Feed { return feed{l: l, key: key} }

type feed struct {
	l   Link
	key string
}

func (f feed) Transactions(ctx context.Context, accountID string, since time.Time) ([]bankfeed.Transaction, error) {
	c, err := f.l.client(f.key)
	if err != nil {
		return nil, err
	}
	txs, err := c.Transactions(ctx, accountID, since)
	return txs, feedError(err)
}
