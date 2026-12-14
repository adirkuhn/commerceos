package revolutbusiness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

// Link implements bankfeed.KeyLink for Revolut Business. Whether key links
// are switched on is the caller's check: Link itself only talks to Revolut.
type Link struct {
	// BaseURL is the Business API; empty is DefaultBaseURL.
	BaseURL string
	HTTP    *http.Client
}

func (l Link) client(a bankfeed.KeyAccess) (*Client, error) {
	key := strings.TrimSpace(a.Key)
	if key == "" {
		return nil, bankfeed.ErrNotConfigured
	}
	c := &Client{BaseURL: l.BaseURL, Key: key, HTTP: l.HTTP}
	if strings.TrimSpace(a.SigningKey) != "" {
		signer, err := crypto.ParseSigningKey(a.SigningKey)
		if err != nil {
			return nil, fmt.Errorf("%w: the signing key cannot be read", bankfeed.ErrNotConfigured)
		}
		c.SigningKey = signer
	}
	return c, nil
}

// feedErrors says what each refusal means for the link.
var feedErrors = []struct{ from, to error }{
	{ErrKeyRejected, bankfeed.ErrKeyRejected},
	{ErrPermission, bankfeed.ErrPermission},
	{ErrSignature, bankfeed.ErrSignature},
	{ErrIPRejected, bankfeed.ErrIPNotAllowed},
	{ErrTimestamp, bankfeed.ErrClock},
	{ErrRateLimited, bankfeed.ErrRateLimited},
}

// feedError tells the caller what an error means for the link; Revolut's
// own words stay in the text, for the log.
func feedError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	for _, e := range feedErrors {
		if errors.Is(err, e.from) {
			return fmt.Errorf("%w (%v)", e.to, err)
		}
	}
	return fmt.Errorf("%w: %v", bankfeed.ErrFailed, err)
}

// Accounts lists the active accounts the key reads.
func (l Link) Accounts(ctx context.Context, access bankfeed.KeyAccess) ([]bankfeed.Account, error) {
	c, err := l.client(access)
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
func (l Link) Feed(access bankfeed.KeyAccess) bankfeed.Feed { return feed{l: l, access: access} }

type feed struct {
	l      Link
	access bankfeed.KeyAccess
}

func (f feed) Transactions(ctx context.Context, accountID string, since time.Time) ([]bankfeed.Transaction, error) {
	c, err := f.l.client(f.access)
	if err != nil {
		return nil, err
	}
	txs, err := c.Transactions(ctx, accountID, since)
	return txs, feedError(err)
}
