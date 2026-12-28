package banking

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// FormatAPI names what a live connection fetched, stored as an import.
const FormatAPI = "api"

const (
	// defaultConsent is asked for when the bank names no maximum.
	defaultConsent = 90 * 24 * time.Hour
	// maxConsent bounds what is asked for, whatever the bank allows.
	maxConsent = 180 * 24 * time.Hour
	// connectionsLink is the page a notification about a connection opens.
	connectionsLink = "/bank/connections"
)

// EnableBankingApp is a shop's Enable Banking application: its id and its
// RSA private key (PEM), opened for one use.
type EnableBankingApp struct {
	AppID  string
	KeyPEM string
}

// Feeds is what this installation can connect with. Each shop switches
// connections on and sets up its own Enable Banking application in its
// settings (banking.ConnectionSettings); everything is refused for a shop
// that has them off, Revolut keys included.
type Feeds struct {
	// Consent makes an Enable Banking link for a shop's application; nil
	// leaves Enable Banking out.
	Consent func(ctx context.Context, app EnableBankingApp) (bankfeed.ConsentLink, error)
	// Check tries a shop's application without asking a bank for access.
	Check func(ctx context.Context, app EnableBankingApp) error
	// Keys reads Revolut Business with a key; nil leaves it out.
	Keys bankfeed.KeyLink
	// Drafts puts supplier payments in Revolut Business as payment
	// drafts; nil leaves paying through Revolut out.
	Drafts bankfeed.DraftLink
	// Secret seals keys at rest (internal/crypto).
	Secret string
	// RedirectURL is where the bank sends the user back to.
	RedirectURL string
}

// Notifier tells the shop.
type Notifier interface {
	Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
}

// Availability says which ways to connect the shop has switched on.
type Availability struct {
	Enabled       bool
	EnableBanking bool
	Revolut       bool
}

// SyncResult counts what one reading of a connection brought in.
type SyncResult struct {
	Added, Skipped, Adopted int
}

// WithFeeds turns on the live connection use cases.
func (s *Service) WithFeeds(f Feeds, conns banking.ConnectionRepository, settings banking.ConnectionSettingsRepository, notifier Notifier) *Service {
	s.feeds, s.conns, s.settings, s.notifier = f, conns, settings, notifier
	return s
}

// Availability reports which ways to connect the shop has on.
func (s *Service) Availability(ctx context.Context) (Availability, error) {
	if s.conns == nil || s.settings == nil {
		return Availability{}, nil
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return Availability{}, err
	}
	if !st.Enabled {
		return Availability{}, nil
	}
	return Availability{
		Enabled:       true,
		EnableBanking: s.feeds.Consent != nil && st.ReadyForEnableBanking(),
		Revolut:       s.feeds.Keys != nil,
	}, nil
}

// loadSettings reads the shop's connection settings.
func (s *Service) loadSettings(ctx context.Context) (*banking.ConnectionSettings, error) {
	var st *banking.ConnectionSettings
	err := s.run(ctx, "bankConnectionSettings", func(ctx context.Context) error {
		var err error
		st, err = s.settings.GetSettings(ctx)
		return err
	})
	return st, err
}

// live is the shop's settings while it has connections on;
// ErrConnectionsOff otherwise.
func (s *Service) live(ctx context.Context) (*banking.ConnectionSettings, error) {
	if s.conns == nil || s.settings == nil {
		return nil, banking.ErrConnectionsOff
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled {
		return nil, banking.ErrConnectionsOff
	}
	return st, nil
}

// enableBankingApp opens the shop's application; ErrConnectionNotSetUp
// without one (or when the installation has no Enable Banking).
func (s *Service) enableBankingApp(st *banking.ConnectionSettings) (EnableBankingApp, error) {
	if s.feeds.Consent == nil || !st.ReadyForEnableBanking() {
		return EnableBankingApp{}, banking.ErrConnectionNotSetUp
	}
	key, err := crypto.Decrypt(s.feeds.Secret, st.EnableBankingKeyEncrypted)
	if err != nil {
		log.Printf("bank connection settings: the Enable Banking key does not open: %v", err)
		return EnableBankingApp{}, banking.ErrConnectionNotSetUp
	}
	return EnableBankingApp{AppID: st.EnableBankingAppID, KeyPEM: key}, nil
}

// admin refuses anyone but an owner or admin of the shop.
func admin(ctx context.Context) error {
	if !tenant.IsTenantAdmin(ctx) {
		return banking.ErrConnectionForbidden
	}
	return nil
}

// consent is the consent link for a user's request: owners and admins.
func (s *Service) consent(ctx context.Context) (bankfeed.ConsentLink, error) {
	st, err := s.live(ctx)
	if err != nil {
		return nil, err
	}
	if err := admin(ctx); err != nil {
		return nil, err
	}
	return s.linkFor(ctx, st)
}

// consentLink is the consent link itself, also for the scheduled sync.
func (s *Service) consentLink(ctx context.Context) (bankfeed.ConsentLink, error) {
	st, err := s.live(ctx)
	if err != nil {
		return nil, err
	}
	return s.linkFor(ctx, st)
}

func (s *Service) linkFor(ctx context.Context, st *banking.ConnectionSettings) (bankfeed.ConsentLink, error) {
	app, err := s.enableBankingApp(st)
	if err != nil {
		return nil, err
	}
	l, err := s.feeds.Consent(ctx, app)
	if err != nil {
		return nil, feedErr(err)
	}
	return l, nil
}

// keys is the key link for a user's request: owners and admins.
func (s *Service) keys(ctx context.Context) (bankfeed.KeyLink, error) {
	if _, err := s.live(ctx); err != nil {
		return nil, err
	}
	if err := admin(ctx); err != nil {
		return nil, err
	}
	return s.keyLink(ctx)
}

// keyLink is the key link itself, also for the scheduled sync.
func (s *Service) keyLink(ctx context.Context) (bankfeed.KeyLink, error) {
	if _, err := s.live(ctx); err != nil {
		return nil, err
	}
	if s.feeds.Keys == nil {
		return nil, banking.ErrConnectionNotSetUp
	}
	return s.feeds.Keys, nil
}

// feedErrors are the provider's refusals the shop is told the reason for.
var feedErrors = []struct {
	from error
	to   *errs.Coded
}{
	{bankfeed.ErrExpired, banking.ErrConnectionExpired},
	{bankfeed.ErrKeyRejected, banking.ErrConnectionKeyRejected},
	{bankfeed.ErrPermission, banking.ErrConnectionPermission},
	{bankfeed.ErrSignature, banking.ErrConnectionSignature},
	{bankfeed.ErrIPNotAllowed, banking.ErrConnectionIPNotAllowed},
	{bankfeed.ErrClock, banking.ErrConnectionClock},
	{bankfeed.ErrRateLimited, banking.ErrConnectionRateLimited},
}

// feedErr turns a provider's error into the API's coded one. The cause is
// logged, never shown: it may hold what the bank said.
func feedErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, banking.ErrConnectionsOff), errors.Is(err, banking.ErrConnectionNotSetUp):
		return err
	case errors.Is(err, bankfeed.ErrOff):
		return banking.ErrConnectionsOff
	case errors.Is(err, bankfeed.ErrNotConfigured):
		return banking.ErrConnectionNotSetUp
	case errors.Is(err, banking.ErrCurrencyMismatch):
		return err
	}
	log.Printf("bank connection: %v", err)
	for _, e := range feedErrors {
		if errors.Is(err, e.from) {
			return e.to
		}
	}
	return banking.ErrConnectionFailed
}

// Banks lists the banks of a country a consent can be given at.
func (s *Service) Banks(ctx context.Context, country string) ([]bankfeed.Bank, error) {
	l, err := s.consent(ctx)
	if err != nil {
		return nil, err
	}
	banks, err := l.Banks(ctx, strings.ToUpper(strings.TrimSpace(country)))
	return banks, feedErr(err)
}

func newState() (state, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	state = hex.EncodeToString(b)
	return state, hashState(state), nil
}

func hashState(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// StartConsent asks bankName for access and returns where to send the
// user. With connectionID it renews that connection's consent.
func (s *Service) StartConsent(ctx context.Context, country, bankName, connectionID string) (string, error) {
	l, err := s.consent(ctx)
	if err != nil {
		return "", err
	}
	state, hash, err := newState()
	if err != nil {
		return "", fmt.Errorf("startConsent: %w", err)
	}
	now := s.now().UTC()
	var c *banking.Connection
	err = s.run(ctx, "startConsent", func(ctx context.Context) error {
		if connectionID != "" {
			found, err := s.conns.GetConnection(ctx, connectionID)
			if err != nil {
				return err
			}
			if err := found.Reauthorise(country, bankName, hash, now); err != nil {
				return err
			}
			c = found
			return s.conns.SaveConnection(ctx, c)
		}
		made, err := banking.NewConsentConnection(tenant.IDFromContext(ctx), country, bankName, hash, now)
		if err != nil {
			return err
		}
		if u := tenant.UserIDFromContext(ctx); u != "" {
			made.CreatedBy = &u
		}
		if err := s.conns.CreateConnection(ctx, made); err != nil {
			return err
		}
		c = made
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionCreated, c.ID, eventrecord.Data{"provider": string(c.Provider)})
	})
	if err != nil {
		return "", err
	}
	valid := s.consentLength(ctx, l, c.Country, c.BankName)
	url, err := l.Authorize(ctx, bankfeed.Authorization{
		Bank: c.BankName, Country: c.Country, State: state, RedirectURL: s.feeds.RedirectURL, ValidUntil: now.Add(valid),
	})
	if err != nil {
		if connectionID == "" {
			if derr := s.run(ctx, "startConsent", func(ctx context.Context) error { return s.conns.DeleteConnection(ctx, c.ID) }); derr != nil {
				log.Printf("bank connection %s: drop the unstarted consent: %v", c.ID, derr)
			}
		}
		return "", feedErr(err)
	}
	return url, nil
}

// consentLength is how long to ask access for: the bank's maximum, within
// bounds.
func (s *Service) consentLength(ctx context.Context, l bankfeed.ConsentLink, country, bankName string) time.Duration {
	banks, err := l.Banks(ctx, country)
	if err != nil {
		return defaultConsent
	}
	for _, b := range banks {
		if b.Name == bankName && b.MaxConsent > 0 {
			if b.MaxConsent > maxConsent {
				return maxConsent
			}
			return b.MaxConsent
		}
	}
	return defaultConsent
}

// CompleteConsent finishes a consent with what the bank sent back, and
// reads the accounts it gave access to: each into the shop's account with
// its IBAN, or a new one.
func (s *Service) CompleteConsent(ctx context.Context, state, code string) (*banking.Connection, error) {
	l, err := s.consent(ctx)
	if err != nil {
		return nil, err
	}
	var c *banking.Connection
	if err := s.run(ctx, "completeConsent", func(ctx context.Context) error {
		c, err = s.conns.ConnectionByState(ctx, hashState(strings.TrimSpace(state)))
		return err
	}); err != nil {
		return nil, err
	}
	session, err := l.Session(ctx, strings.TrimSpace(code))
	if err != nil {
		return nil, feedErr(err)
	}
	old := c.SessionID
	c.Authorised(session.ID, session.ValidUntil, s.now().UTC())
	if err := s.run(ctx, "completeConsent", func(ctx context.Context) error {
		if err := s.conns.SaveConnection(ctx, c); err != nil {
			return err
		}
		return s.offer(ctx, c, session.Accounts)
	}); err != nil {
		return nil, err
	}
	if old != "" && old != session.ID {
		if err := l.Close(ctx, old); err != nil {
			log.Printf("bank connection %s: close the old consent: %v", c.ID, err)
		}
	}
	return c, nil
}

// ConnectKey links Revolut Business with an API key that needs no signed
// requests; one that does starts with GenerateSigningKey.
func (s *Service) ConnectKey(ctx context.Context, key string) (*banking.Connection, error) {
	kl, err := s.keys(ctx)
	if err != nil {
		return nil, err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, banking.ErrConnectionKeyRequired
	}
	accounts, err := kl.Accounts(ctx, bankfeed.KeyAccess{Key: key})
	if err != nil {
		return nil, feedErr(err)
	}
	sealed, err := crypto.Encrypt(s.feeds.Secret, key)
	if err != nil {
		return nil, fmt.Errorf("connectKey: seal: %w", err)
	}
	var c *banking.Connection
	err = s.run(ctx, "connectKey", func(ctx context.Context) error {
		made, err := banking.NewKeyConnection(tenant.IDFromContext(ctx), sealed, s.now().UTC())
		if err != nil {
			return err
		}
		if u := tenant.UserIDFromContext(ctx); u != "" {
			made.CreatedBy = &u
		}
		if err := s.conns.CreateConnection(ctx, made); err != nil {
			return err
		}
		c = made
		if err := eventrecord.Record(ctx, s.outbox, events.BankConnectionCreated, c.ID, eventrecord.Data{"provider": string(c.Provider)}); err != nil {
			return err
		}
		return s.offer(ctx, c, accounts)
	})
	return c, err
}

// ReplaceKey puts a new key on a Revolut connection: one Revolut refuses,
// or the first on a connection made with its signing key. Revolut is asked
// for the accounts with it, signed with the connection's signing key.
func (s *Service) ReplaceKey(ctx context.Context, id, key string) (*banking.Connection, error) {
	kl, err := s.keys(ctx)
	if err != nil {
		return nil, err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, banking.ErrConnectionKeyRequired
	}
	var c *banking.Connection
	if err := s.run(ctx, "replaceKey", func(ctx context.Context) error {
		c, err = s.conns.GetConnection(ctx, id)
		return err
	}); err != nil {
		return nil, err
	}
	if c.Provider != banking.FeedRevolut {
		return nil, banking.ErrConnectionWrongKind
	}
	signing, err := s.signingKey(*c)
	if err != nil {
		return nil, err
	}
	accounts, err := kl.Accounts(ctx, bankfeed.KeyAccess{Key: key, SigningKey: signing})
	if err != nil {
		return nil, feedErr(err)
	}
	sealed, err := crypto.Encrypt(s.feeds.Secret, key)
	if err != nil {
		return nil, fmt.Errorf("replaceKey: seal: %w", err)
	}
	err = s.run(ctx, "replaceKey", func(ctx context.Context) error {
		if c, err = s.conns.GetConnection(ctx, id); err != nil {
			return err
		}
		if err := c.ReplaceKey(sealed, s.now().UTC()); err != nil {
			return err
		}
		if err := s.conns.SaveConnection(ctx, c); err != nil {
			return err
		}
		return s.offer(ctx, c, accounts)
	})
	return c, err
}

// GenerateSigningKey makes a key pair for signing a Revolut connection's
// requests and keeps the private key sealed; its public key
// (SigningPublicKey) goes into Revolut's API Console with the API key.
// Without connectionID it starts a connection that waits for that API key
// (ReplaceKey); with one, that connection signs with the new key from now
// on.
func (s *Service) GenerateSigningKey(ctx context.Context, connectionID string) (*banking.Connection, error) {
	if _, err := s.keys(ctx); err != nil {
		return nil, err
	}
	priv, err := crypto.NewSigningKey()
	if err != nil {
		return nil, fmt.Errorf("generateSigningKey: %w", err)
	}
	sealed, err := crypto.Encrypt(s.feeds.Secret, priv)
	if err != nil {
		return nil, fmt.Errorf("generateSigningKey: seal: %w", err)
	}
	now := s.now().UTC()
	var c *banking.Connection
	err = s.run(ctx, "generateSigningKey", func(ctx context.Context) error {
		if connectionID == "" {
			made, err := banking.NewSigningKeyConnection(tenant.IDFromContext(ctx), sealed, now)
			if err != nil {
				return err
			}
			if u := tenant.UserIDFromContext(ctx); u != "" {
				made.CreatedBy = &u
			}
			if err := s.conns.CreateConnection(ctx, made); err != nil {
				return err
			}
			c = made
			if err := eventrecord.Record(ctx, s.outbox, events.BankConnectionCreated, c.ID, eventrecord.Data{"provider": string(c.Provider)}); err != nil {
				return err
			}
		} else {
			found, err := s.conns.GetConnection(ctx, connectionID)
			if err != nil {
				return err
			}
			if err := found.SetSigningKey(sealed, now); err != nil {
				return err
			}
			if err := s.conns.SaveConnection(ctx, found); err != nil {
				return err
			}
			c = found
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionSigningKeyChanged, c.ID, eventrecord.Data{"change": "set"})
	})
	return c, err
}

// RemoveSigningKey sends a Revolut connection's requests unsigned again.
func (s *Service) RemoveSigningKey(ctx context.Context, id string) (*banking.Connection, error) {
	if _, err := s.keys(ctx); err != nil {
		return nil, err
	}
	var c *banking.Connection
	err := s.run(ctx, "removeSigningKey", func(ctx context.Context) error {
		var err error
		if c, err = s.conns.GetConnection(ctx, id); err != nil {
			return err
		}
		if err := c.RemoveSigningKey(s.now().UTC()); err != nil {
			return err
		}
		if err := s.conns.SaveConnection(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionSigningKeyChanged, c.ID, eventrecord.Data{"change": "removed"})
	})
	return c, err
}

// SigningPublicKey is the public key (PEM) of a connection's signing key,
// worked out from the sealed private key; "" without one, or when it no
// longer opens (logged).
func (s *Service) SigningPublicKey(c banking.Connection) string {
	priv, err := s.signingKey(c)
	if err != nil || priv == "" {
		return ""
	}
	pub, err := crypto.SigningPublicKey(priv)
	if err != nil {
		log.Printf("bank connection %s: the signing key cannot be read: %v", c.ID, err)
		return ""
	}
	return pub
}

// signingKey opens a connection's signing key; "" without one.
func (s *Service) signingKey(c banking.Connection) (string, error) {
	if c.SigningKeyEncrypted == "" {
		return "", nil
	}
	priv, err := crypto.Decrypt(s.feeds.Secret, c.SigningKeyEncrypted)
	if err != nil {
		log.Printf("bank connection %s: the signing key does not open: %v", c.ID, err)
		return "", banking.ErrConnectionKeyUnreadable
	}
	return priv, nil
}

// offer keeps the accounts the bank gave access to that the connection
// does not read yet, for the shop to choose from, and records the access.
func (s *Service) offer(ctx context.Context, c *banking.Connection, accounts []bankfeed.Account) error {
	offers := c.Offer(accounts)
	if err := s.conns.SaveOffers(ctx, c.ID, offers); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankConnectionAuthorised, c.ID, eventrecord.Data{
		"provider": string(c.Provider), "accounts": len(c.Accounts), "offered": len(offers)})
}

// ChooseAccounts links the offered accounts the shop ticked; the others
// are not read. Ticking none is allowed. startAfterExisting starts the
// reading of an account that already holds transactions the day after its
// last one, instead of as far back as a first reading goes.
func (s *Service) ChooseAccounts(ctx context.Context, id string, externalIDs []string, startAfterExisting bool) (*banking.Connection, error) {
	if s.conns == nil {
		return nil, banking.ErrConnectionNotFound
	}
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var c *banking.Connection
	err := s.run(ctx, "chooseBankAccounts", func(ctx context.Context) error {
		var err error
		if c, err = s.conns.GetConnection(ctx, id); err != nil {
			return err
		}
		offered := len(c.Offers)
		chosen, err := c.Choose(externalIDs)
		if err != nil {
			return err
		}
		accounts := make([]bankfeed.Account, len(chosen))
		for i, o := range chosen {
			accounts[i] = bankfeed.Account{ExternalID: o.ExternalID, Name: o.Name, IBAN: o.IBAN, Currency: o.Currency}
		}
		if err := s.linkAccounts(ctx, c, accounts, startAfterExisting); err != nil {
			return err
		}
		if err := s.conns.SaveOffers(ctx, c.ID, nil); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionAccountsChosen, c.ID, eventrecord.Data{
			"linked": len(chosen), "left_out": offered - len(chosen)})
	})
	return c, err
}

// linkAccounts reads each account the bank gave access to into the shop's
// account with its IBAN, or into a new bank account. An account already
// read through another connection is left alone.
func (s *Service) linkAccounts(ctx context.Context, c *banking.Connection, accounts []bankfeed.Account, startAfterExisting bool) error {
	known := map[string]bool{}
	for _, a := range c.Accounts {
		known[a.ExternalID] = true
	}
	now := s.now().UTC()
	for _, fa := range accounts {
		if fa.ExternalID == "" || known[fa.ExternalID] {
			continue
		}
		iban := bank.NormalizeIBAN(fa.IBAN)
		if iban != "" && !bank.ValidIBAN(iban) {
			iban = ""
		}
		var acc *banking.Account
		if iban != "" {
			found, err := s.repo.AccountByIBAN(ctx, iban)
			if err != nil {
				return err
			}
			acc = found
		}
		if acc == nil {
			currency := strings.ToUpper(strings.TrimSpace(fa.Currency))
			if currency == "" {
				continue
			}
			made, err := banking.NewAccount(c.TenantID, banking.AccountInput{
				Name: accountName(c.BankName, fa, currency), Kind: banking.KindBank, IBAN: iban, Currency: currency, Active: true,
			}, now)
			if err != nil {
				return err
			}
			if err := s.repo.CreateAccount(ctx, made); err != nil {
				return err
			}
			if err := s.repo.LinkLedger(ctx, made); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, s.outbox, events.BankAccountCreated, made.ID, eventrecord.Data{"kind": string(made.Kind), "currency": made.Currency}); err != nil {
				return err
			}
			acc = made
		}
		link := banking.LinkedAccount{AccountID: acc.ID, ExternalID: fa.ExternalID}
		if startAfterExisting && s.sources != nil {
			span, err := s.sources.Span(ctx, acc.ID)
			if err != nil {
				return err
			}
			if span.Last != nil {
				start := span.Last.AddDate(0, 0, 1)
				link.StartFrom = &start
			}
		}
		err := s.conns.LinkAccount(ctx, c.ID, link)
		if errors.Is(err, banking.ErrConnectionAccountTaken) {
			continue
		}
		if err != nil {
			return err
		}
		c.Accounts = append(c.Accounts, link)
		known[fa.ExternalID] = true
	}
	return nil
}

// accountName names a new account after the bank's name for it, else the
// bank and the account's currency.
func accountName(bankName string, a bankfeed.Account, currency string) string {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = bankName + " " + currency
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	return name
}

// ListConnections lists the shop's connections.
func (s *Service) ListConnections(ctx context.Context) ([]banking.Connection, error) {
	if s.conns == nil {
		return nil, nil
	}
	var out []banking.Connection
	err := s.run(ctx, "listConnections", func(ctx context.Context) error {
		var err error
		if out, err = s.conns.ListConnections(ctx); err != nil {
			return err
		}
		for i := range out {
			if err := s.describeOffers(ctx, &out[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// describeOffers fills in, on each offer, the shop's account it would be
// read into when that account already holds transactions: the shop sees
// the overlap before it chooses.
func (s *Service) describeOffers(ctx context.Context, c *banking.Connection) error {
	now := s.now().UTC()
	for i, o := range c.Offers {
		e, err := s.existingFor(ctx, o, now)
		if err != nil {
			return err
		}
		c.Offers[i].Existing = e
	}
	return nil
}

// Disconnect removes a connection; a consent is closed at the bank where
// it can be. The transactions it brought in stay.
func (s *Service) Disconnect(ctx context.Context, id string) error {
	if s.conns == nil {
		return banking.ErrConnectionNotFound
	}
	if err := admin(ctx); err != nil {
		return err
	}
	var c *banking.Connection
	err := s.run(ctx, "disconnect", func(ctx context.Context) error {
		var err error
		if c, err = s.conns.GetConnection(ctx, id); err != nil {
			return err
		}
		if err := s.conns.DeleteConnection(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionDeleted, id, eventrecord.Data{"provider": string(c.Provider)})
	})
	if err != nil {
		return err
	}
	if c.SessionID != "" {
		if l, err := s.consentLink(ctx); err == nil {
			if err := l.Close(ctx, c.SessionID); err != nil {
				log.Printf("bank connection %s: close the consent: %v", id, err)
			}
		}
	}
	return nil
}

// UnlinkAccount stops reading an account through a connection.
func (s *Service) UnlinkAccount(ctx context.Context, id, accountID string) error {
	if s.conns == nil {
		return banking.ErrConnectionNotFound
	}
	if err := admin(ctx); err != nil {
		return err
	}
	return s.run(ctx, "unlinkAccount", func(ctx context.Context) error {
		if _, err := s.conns.GetConnection(ctx, id); err != nil {
			return err
		}
		if err := s.conns.UnlinkAccount(ctx, id, accountID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionAccountUnlinked, id, eventrecord.Data{"account_id": accountID})
	})
}

// SyncNow reads a connection at once, whatever its schedule. A Revolut
// key is always tried again, whatever it was refused for last time.
func (s *Service) SyncNow(ctx context.Context, id string) (*SyncResult, error) {
	if _, err := s.live(ctx); err != nil {
		return nil, err
	}
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var c *banking.Connection
	if err := s.run(ctx, "syncNow", func(ctx context.Context) error {
		var err error
		c, err = s.conns.GetConnection(ctx, id)
		return err
	}); err != nil {
		return nil, err
	}
	switch c.Status(s.now().UTC()) {
	case banking.ConnectionPending:
		return nil, banking.ErrConnectionNotAuthorised
	case banking.ConnectionExpired:
		return nil, banking.ErrConnectionExpired
	}
	res, err := s.syncOne(ctx, c)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// syncOne reads every account of the connection and records how it went.
// A failure is put off and told once per run of failures.
func (s *Service) syncOne(ctx context.Context, c *banking.Connection) (SyncResult, error) {
	res, err := s.fetch(ctx, c)
	now := s.now().UTC()
	code, first := "", false
	if err != nil {
		code = banking.ErrConnectionFailed.Code()
		var coded interface{ Code() string }
		if errors.As(err, &coded) {
			code = coded.Code()
		}
		first = c.Failed(now, code, errors.Is(err, banking.ErrConnectionRateLimited))
	} else {
		c.Succeeded(now)
	}
	if serr := s.run(ctx, "syncConnection", func(ctx context.Context) error {
		if err := s.conns.SaveConnection(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionSynced, c.ID, eventrecord.Data{
			"provider": string(c.Provider), "ok": code == "", "added": res.Added, "skipped": res.Skipped, "adopted": res.Adopted, "error_code": code})
	}); serr != nil {
		return res, serr
	}
	if first && s.notifier != nil {
		if _, nerr := s.notifier.Execute(ctx, appnotifications.CreateNotificationInput{
			Type: notificationsDomain.TypeBankConnectionFailing, Params: map[string]any{"bank": c.BankName}, Link: connectionsLink}); nerr != nil {
			log.Printf("bank connection %s: notify: %v", c.ID, nerr)
		}
	}
	return res, err
}

// fetch reads each linked account from where it was last read (with some
// overlap) and stores what is new as an import, matched like a file's.
func (s *Service) fetch(ctx context.Context, c *banking.Connection) (SyncResult, error) {
	var res SyncResult
	feed, err := s.feedFor(ctx, c)
	if err != nil {
		return res, err
	}
	for _, link := range c.Accounts {
		now := s.now().UTC()
		txs, err := feed.Transactions(ctx, link.ExternalID, banking.SyncFrom(link, now))
		if err != nil {
			return res, feedErr(err)
		}
		err = s.run(ctx, "storeFeed", func(ctx context.Context) error {
			sum, err := s.repo.GetAccount(ctx, link.AccountID)
			if err != nil {
				return err
			}
			a := sum.Account
			ts, err := banking.FromFeed(a, txs, now)
			if err != nil {
				return err
			}
			imp := &banking.Import{TenantID: a.TenantID, AccountID: a.ID, Format: FormatAPI, Provider: c.Provider, CreatedAt: now}
			added, err := s.store(ctx, imp, ts)
			if err != nil {
				return err
			}
			if err := s.matchNew(ctx, a, added); err != nil {
				return err
			}
			if err := s.conns.MarkSynced(ctx, c.ID, a.ID, now); err != nil {
				return err
			}
			res.Added += imp.Added
			res.Skipped += imp.Skipped
			res.Adopted += imp.Adopted
			return nil
		})
		if err != nil {
			return res, err
		}
		s.keepBalance(ctx, feed, link)
	}
	return res, nil
}

// keepBalance records the booked balance the bank reports for the
// account, when the feed gives one. It is a check, not part of the
// reading: a failure is logged and the reading still counts.
func (s *Service) keepBalance(ctx context.Context, feed bankfeed.Feed, link banking.LinkedAccount) {
	bf, ok := feed.(bankfeed.BalanceFeed)
	if !ok || s.balances == nil {
		return
	}
	b, ok, err := bf.Balance(ctx, link.ExternalID)
	if err != nil {
		log.Printf("bank account %s: read the reported balance: %v", link.AccountID, err)
		return
	}
	if !ok {
		// Only available or expected balances (pending items): nothing to
		// compare booked transactions with. Said on the account (#328).
		if len(b.Types) == 0 {
			return
		}
		log.Printf("bank account %s: no booked balance among the types %v", link.AccountID, b.Types)
		if err := s.run(ctx, "keepUnusableBalance", func(ctx context.Context) error {
			return s.balances.SaveUnusableBalance(ctx, link.AccountID, b.Types)
		}); err != nil {
			log.Printf("bank account %s: keep the unusable balance types: %v", link.AccountID, err)
		}
		return
	}
	err = s.run(ctx, "keepReportedBalance", func(ctx context.Context) error {
		sum, err := s.repo.GetAccount(ctx, link.AccountID)
		if err != nil {
			return err
		}
		if b.Currency != "" && b.Currency != sum.Currency {
			return nil
		}
		y, m, d := b.On.Date()
		return s.balances.SaveReportedBalance(ctx, link.AccountID, banking.ReportedBalance{AmountMinor: b.AmountMinor, On: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)})
	})
	if err != nil {
		log.Printf("bank account %s: keep the reported balance: %v", link.AccountID, err)
	}
}

func (s *Service) feedFor(ctx context.Context, c *banking.Connection) (bankfeed.Feed, error) {
	if c.Provider == banking.FeedRevolut {
		kl, err := s.keyLink(ctx)
		if err != nil {
			return nil, err
		}
		key, err := crypto.Decrypt(s.feeds.Secret, c.KeyEncrypted)
		if err != nil {
			log.Printf("bank connection %s: the API key does not open: %v", c.ID, err)
			return nil, banking.ErrConnectionKeyUnreadable
		}
		signing, err := s.signingKey(*c)
		if err != nil {
			return nil, err
		}
		return kl.Feed(bankfeed.KeyAccess{Key: key, SigningKey: signing}), nil
	}
	l, err := s.consentLink(ctx)
	if err != nil {
		return nil, err
	}
	return sessionFeed{l: l, session: c.SessionID}, nil
}

// sessionFeed reads through a consent; the provider addresses accounts by
// their own id, so the session is only kept for clarity.
type sessionFeed struct {
	l       bankfeed.ConsentLink
	session string
}

func (f sessionFeed) Transactions(ctx context.Context, accountID string, since time.Time) ([]bankfeed.Transaction, error) {
	return f.l.Transactions(ctx, accountID, since)
}

// Balance passes on the provider's reported balance, when it gives one.
func (f sessionFeed) Balance(ctx context.Context, accountID string) (bankfeed.Balance, bool, error) {
	bf, ok := f.l.(bankfeed.BalanceFeed)
	if !ok {
		return bankfeed.Balance{}, false, nil
	}
	return bf.Balance(ctx, accountID)
}

// Syncer is the scheduled job: once a day it reads the live connections
// of every shop that has them on, and it warns of consents ending within
// a week. A shop with connections off is left alone.
type Syncer struct{ s *Service }

func (s *Service) Syncer() *Syncer { return &Syncer{s: s} }

func (j *Syncer) Run(ctx context.Context) error {
	s := j.s
	if s.conns == nil || s.settings == nil {
		return nil
	}
	var all []banking.Connection
	if err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.db, func(ctx context.Context) error {
		var err error
		all, err = s.conns.ListAll(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("syncBankConnections: %w", err)
	}
	shops := map[string]*banking.ConnectionSettings{}
	synced := map[string]bool{}
	for i := range all {
		c := &all[i]
		tctx := tenant.AsTenant(ctx, c.TenantID)
		st, seen := shops[c.TenantID]
		if !seen {
			var err error
			if st, err = s.loadSettings(tctx); err != nil {
				log.Printf("bank connection %s: settings: %v", c.ID, err)
				continue
			}
			shops[c.TenantID] = st
		}
		now := s.now().UTC()
		if c.Abandoned(now, st.CleanupAfter()) {
			s.clearAbandoned(tctx, c)
			continue
		}
		if !st.Enabled {
			continue
		}
		if c.NeedsExpiryWarning(now) {
			s.warnExpiry(tctx, c, now)
		}
		if c.Due(now) {
			if _, err := s.syncOne(tctx, c); err != nil {
				log.Printf("bank connection %s: %v", c.ID, err)
			}
			synced[c.TenantID] = true
		}
	}
	// Once a day, after the shop's banks were read, look at all its
	// unmatched transactions again: documents added since may now be the
	// clear match of an older transaction.
	for tenantID := range synced {
		if _, err := s.SearchProposals(tenant.AsTenant(ctx, tenantID)); err != nil {
			log.Printf("bank proposals for tenant %s: %v", tenantID, err)
		}
	}
	return nil
}

// clearAbandoned removes a consent never given at the bank, or one that
// ended long enough ago, also while the shop has connections off. The
// transactions it brought in stay; the consent is closed at the bank
// where that can still be done.
func (s *Service) clearAbandoned(ctx context.Context, c *banking.Connection) {
	if err := s.run(ctx, "clearAbandonedConnection", func(ctx context.Context) error {
		if err := s.conns.DeleteConnection(ctx, c.ID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionDeleted, c.ID, eventrecord.Data{
			"provider": string(c.Provider), "reason": "abandoned"})
	}); err != nil {
		log.Printf("bank connection %s: clear away: %v", c.ID, err)
		return
	}
	if c.SessionID == "" {
		return
	}
	if l, err := s.consentLink(ctx); err == nil {
		if err := l.Close(ctx, c.SessionID); err != nil {
			log.Printf("bank connection %s: close the ended consent: %v", c.ID, err)
		}
	}
}

func (s *Service) warnExpiry(ctx context.Context, c *banking.Connection, now time.Time) {
	c.WarnedExpiry(now)
	if err := s.run(ctx, "warnExpiry", func(ctx context.Context) error {
		return s.conns.SaveConnection(ctx, c)
	}); err != nil {
		log.Printf("bank connection %s: keep the warning: %v", c.ID, err)
		return
	}
	if s.notifier == nil {
		return
	}
	if _, err := s.notifier.Execute(ctx, appnotifications.CreateNotificationInput{
		Type:   notificationsDomain.TypeBankConsentExpiring,
		Params: map[string]any{"bank": c.BankName, "date": c.ValidUntil.Format(time.DateOnly)},
		Link:   connectionsLink,
	}); err != nil {
		log.Printf("bank connection %s: notify: %v", c.ID, err)
	}
}
