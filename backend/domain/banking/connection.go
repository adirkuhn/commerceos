package banking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrConnectionsOff          = errs.New("BANK_CONNECTIONS_OFF", "live bank connections are switched off; an owner or admin turns them on in Settings > Bank connections")
	ErrConnectionNotSetUp      = errs.New("BANK_CONNECTION_NOT_SET_UP", "this way of connecting is not set up; an owner or admin sets it up in Settings > Bank connections")
	ErrConnectionNotFound      = errs.New("BANK_CONNECTION_NOT_FOUND", "bank connection not found")
	ErrConnectionCountry       = errs.New("BANK_CONNECTION_INVALID_COUNTRY", "the country is a two-letter code")
	ErrConnectionBankRequired  = errs.New("BANK_CONNECTION_BANK_REQUIRED", "choose the bank to connect")
	ErrConnectionKeyRequired   = errs.New("BANK_CONNECTION_KEY_REQUIRED", "paste the API key the bank gave you")
	ErrConnectionStateUnknown  = errs.New("BANK_CONNECTION_STATE_UNKNOWN", "this answer from the bank does not belong to a connection being made; start again")
	ErrConnectionNotAuthorised = errs.New("BANK_CONNECTION_NOT_AUTHORISED", "the bank has not given access yet")
	ErrConnectionExpired       = errs.New("BANK_CONNECTION_EXPIRED", "the bank no longer gives access; connect again")
	ErrConnectionRateLimited   = errs.New("BANK_CONNECTION_RATE_LIMITED", "the bank allows no more fetches for now; it is tried again later")
	ErrConnectionFailed        = errs.New("BANK_CONNECTION_FAILED", "the bank connection could not be read")
	ErrConnectionWrongKind     = errs.New("BANK_CONNECTION_WRONG_KIND", "this connection is not made that way")
	ErrConnectionAccountTaken  = errs.New("BANK_CONNECTION_ACCOUNT_TAKEN", "the account is already read through another connection")
	ErrConnectionNoAccounts    = errs.New("BANK_CONNECTION_NO_ACCOUNTS", "the bank gave access to no account")
	ErrConnectionForbidden     = errs.New("BANK_CONNECTION_FORBIDDEN", "only an owner or admin can connect, read or remove a bank connection")
)

// FeedProvider is who a live connection reads through.
type FeedProvider string

const (
	// FeedEnableBanking is a PSD2 consent given at the bank.
	FeedEnableBanking FeedProvider = "enablebanking"
	// FeedRevolut is a Revolut Business read-only API key.
	FeedRevolut FeedProvider = "revolut"
)

// ConnectionStatus is how a connection stands, worked out from its state.
type ConnectionStatus string

const (
	ConnectionPending    ConnectionStatus = "pending"
	ConnectionNoAccounts ConnectionStatus = "no_accounts"
	ConnectionLinked     ConnectionStatus = "linked"
	ConnectionFailing    ConnectionStatus = "failing"
	ConnectionExpired    ConnectionStatus = "expired"
)

const (
	// syncEvery is how often a connection is read: once a day, with an
	// hour's slack so a job running hourly does not drift a day.
	syncEvery    = 23 * time.Hour
	firstBackoff = time.Hour
	maxBackoff   = 24 * time.Hour
	// firstSyncDays is how far back the first reading of an account goes.
	firstSyncDays = 90
	// overlapDays is read again on every sync: banks book late.
	overlapDays = 3
	// expiryWarning is how long before a consent ends the shop is told.
	expiryWarning = 7 * 24 * time.Hour
	revolutName   = "Revolut Business"
)

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// LinkedAccount is one of the shop's financial accounts read through a
// connection.
type LinkedAccount struct {
	AccountID  string
	ExternalID string
	// SyncedAt is when the account was last read; nil before the first.
	SyncedAt *time.Time
}

// Connection is a live link to a bank: a consent given at the bank, or an
// API key the account holder made.
type Connection struct {
	ID       string
	TenantID string
	Provider FeedProvider
	BankName string
	Country  string
	// SessionID is the authorised consent session.
	SessionID string
	// KeyEncrypted is the sealed API key of a key connection.
	KeyEncrypted string
	// StateHash finds a consent being given at the bank; "" once given.
	StateHash  string
	ValidUntil *time.Time
	Accounts   []LinkedAccount

	LastSyncedAt   *time.Time
	LastErrorCode  string
	Failures       int
	NextAttemptAt  *time.Time
	ExpiryWarnedAt *time.Time
	CreatedBy      *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// NewConsentConnection starts a consent at bankName, waiting for the bank
// to send the user back with stateHash's state.
func NewConsentConnection(tenantID, country, bankName, stateHash string, now time.Time) (*Connection, error) {
	c := &Connection{TenantID: tenantID, Provider: FeedEnableBanking, CreatedAt: now}
	if err := c.Reauthorise(country, bankName, stateHash, now); err != nil {
		return nil, err
	}
	return c, nil
}

// Reauthorise asks the bank for a new consent; the current one keeps
// working until the new one is given.
func (c *Connection) Reauthorise(country, bankName, stateHash string, now time.Time) error {
	country = strings.ToUpper(strings.TrimSpace(country))
	bankName = strings.TrimSpace(bankName)
	switch {
	case c.Provider != FeedEnableBanking:
		return ErrConnectionWrongKind
	case !countryCode.MatchString(country):
		return ErrConnectionCountry
	case bankName == "" || utf8.RuneCountInString(bankName) > maxName*2:
		return ErrConnectionBankRequired
	}
	c.Country, c.BankName, c.StateHash, c.UpdatedAt = country, bankName, stateHash, now
	return nil
}

// Authorised records the consent the bank gave.
func (c *Connection) Authorised(sessionID string, validUntil time.Time, now time.Time) {
	c.SessionID, c.StateHash, c.ValidUntil = sessionID, "", &validUntil
	c.ExpiryWarnedAt, c.Failures, c.NextAttemptAt, c.LastErrorCode = nil, 0, nil, ""
	c.UpdatedAt = now
}

// NewKeyConnection links with a Revolut Business key (sealed).
func NewKeyConnection(tenantID, keyEncrypted string, now time.Time) (*Connection, error) {
	c := &Connection{TenantID: tenantID, Provider: FeedRevolut, BankName: revolutName, CreatedAt: now}
	if err := c.ReplaceKey(keyEncrypted, now); err != nil {
		return nil, err
	}
	return c, nil
}

// ReplaceKey puts a new key on a key connection.
func (c *Connection) ReplaceKey(keyEncrypted string, now time.Time) error {
	switch {
	case c.Provider != FeedRevolut:
		return ErrConnectionWrongKind
	case keyEncrypted == "":
		return ErrConnectionKeyRequired
	}
	c.KeyEncrypted, c.Failures, c.NextAttemptAt, c.LastErrorCode, c.UpdatedAt = keyEncrypted, 0, nil, "", now
	return nil
}

func (c Connection) authorised() bool {
	if c.Provider == FeedRevolut {
		return c.KeyEncrypted != ""
	}
	return c.SessionID != ""
}

func (c Connection) expired(now time.Time) bool {
	return c.LastErrorCode == ErrConnectionExpired.Code() || (c.ValidUntil != nil && !now.Before(*c.ValidUntil))
}

// Status says how the connection stands at now.
func (c Connection) Status(now time.Time) ConnectionStatus {
	switch {
	case !c.authorised():
		return ConnectionPending
	case c.expired(now):
		return ConnectionExpired
	case c.Failures > 0:
		return ConnectionFailing
	case len(c.Accounts) == 0:
		return ConnectionNoAccounts
	}
	return ConnectionLinked
}

// Due reports whether the scheduled sync should read the connection now.
func (c Connection) Due(now time.Time) bool {
	if !c.authorised() || c.expired(now) || len(c.Accounts) == 0 {
		return false
	}
	if c.NextAttemptAt != nil {
		return !now.Before(*c.NextAttemptAt)
	}
	return c.LastSyncedAt == nil || now.Sub(*c.LastSyncedAt) >= syncEvery
}

// Succeeded records a sync that worked.
func (c *Connection) Succeeded(now time.Time) {
	c.LastSyncedAt, c.Failures, c.NextAttemptAt, c.LastErrorCode = &now, 0, nil, ""
}

// Failed records a sync that failed and puts the next off, longer after
// every failure in a row (a day when the bank limits fetches). It reports
// whether this is the first failure of a run, when the shop is told.
func (c *Connection) Failed(now time.Time, code string, rateLimited bool) (first bool) {
	c.Failures++
	wait := firstBackoff
	for i := 1; i < c.Failures && wait < maxBackoff; i++ {
		wait *= 2
	}
	if wait > maxBackoff || rateLimited {
		wait = maxBackoff
	}
	next := now.Add(wait)
	c.NextAttemptAt, c.LastErrorCode = &next, code
	return c.Failures == 1
}

// NeedsExpiryWarning reports a consent ending within a week that the shop
// has not been told about.
func (c Connection) NeedsExpiryWarning(now time.Time) bool {
	return c.ValidUntil != nil && c.ExpiryWarnedAt == nil &&
		now.Before(*c.ValidUntil) && !now.Before(c.ValidUntil.Add(-expiryWarning))
}

// WarnedExpiry records the shop was told the consent ends.
func (c *Connection) WarnedExpiry(now time.Time) { c.ExpiryWarnedAt = &now }

// SyncFrom is the first booking day to read an account from.
func SyncFrom(a LinkedAccount, now time.Time) time.Time {
	if a.SyncedAt == nil {
		return dateOf(now.AddDate(0, 0, -firstSyncDays))
	}
	return dateOf(a.SyncedAt.AddDate(0, 0, -overlapDays))
}

// FromFeed turns what a live connection read into the account's
// transactions, keyed on the provider's id so a later fetch skips them.
// A transaction without an id is keyed on its contents, numbered when the
// same occurs twice.
func FromFeed(a Account, feed []bankfeed.Transaction, now time.Time) ([]Transaction, error) {
	seen := map[string]int{}
	out := make([]Transaction, 0, len(feed))
	for _, f := range feed {
		if f.AmountMinor == 0 {
			continue
		}
		if f.Currency != "" && f.Currency != a.Currency {
			return nil, ErrCurrencyMismatch
		}
		iban := bank.NormalizeIBAN(f.CounterpartyIBAN)
		desc := clip(bankfeed.CompactSpaces(f.Description))
		var raw string
		if f.ExternalID != "" {
			raw = "api|" + f.ExternalID
			if seen[raw] > 0 {
				continue
			}
		} else {
			raw = fmt.Sprintf("apirow|%s|%d|%s|%s", dateOf(f.BookingDate).Format(time.DateOnly), f.AmountMinor, iban, desc)
		}
		seen[raw]++
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", raw, seen[raw])))
		t := Transaction{
			TenantID: a.TenantID, AccountID: a.ID, BookingDate: dateOf(f.BookingDate), AmountMinor: f.AmountMinor,
			CounterpartyName: clip(bankfeed.CompactSpaces(f.CounterpartyName)), CounterpartyIBAN: iban, Description: desc,
			BankReference: clip(f.ExternalID), Source: SourceAPI, DedupeKey: hex.EncodeToString(sum[:]),
			CreatedAt: now, UpdatedAt: now,
		}
		if f.ValueDate != nil {
			v := dateOf(*f.ValueDate)
			t.ValueDate = &v
		}
		out = append(out, t)
	}
	return out, nil
}

// ConnectionRepository keeps live connections. Every call runs in the
// caller's tenant transaction, except ListDue, which a super-admin context
// runs across shops.
type ConnectionRepository interface {
	ListConnections(ctx context.Context) ([]Connection, error)
	GetConnection(ctx context.Context, id string) (*Connection, error)
	// ConnectionByState finds a consent being given; ErrConnectionStateUnknown
	// when none waits with that state.
	ConnectionByState(ctx context.Context, stateHash string) (*Connection, error)
	CreateConnection(ctx context.Context, c *Connection) error
	// SaveConnection writes the connection's fields, not its accounts.
	SaveConnection(ctx context.Context, c *Connection) error
	DeleteConnection(ctx context.Context, id string) error
	// LinkAccount reads the account through the connection;
	// ErrConnectionAccountTaken when another connection reads it.
	LinkAccount(ctx context.Context, connectionID string, a LinkedAccount) error
	UnlinkAccount(ctx context.Context, connectionID, accountID string) error
	// MarkSynced records when an account was last read.
	MarkSynced(ctx context.Context, connectionID, accountID string, at time.Time) error
	// ListAll lists every shop's connections that are authorised.
	ListAll(ctx context.Context) ([]Connection, error)
}
