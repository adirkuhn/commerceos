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
	ErrConnectionNotOffered    = errs.New("BANK_CONNECTION_NOT_OFFERED", "choose from the accounts the bank gave access to")
	ErrConnectionForbidden     = errs.New("BANK_CONNECTION_FORBIDDEN", "only an owner or admin can connect, read or remove a bank connection")

	// Why Revolut refused a key connection. None stops the daily reading:
	// fixing the key in Revolut is enough for the next one to work.
	ErrConnectionKeyRejected  = errs.New("BANK_CONNECTION_KEY_REJECTED", "Revolut does not accept this API key: it is wrong, revoked or past its expiry date; make a new one and paste it here")
	ErrConnectionPermission   = errs.New("BANK_CONNECTION_PERMISSION", "the API key lacks a permission; in Revolut, give it Accounts read and Transactions read")
	ErrConnectionSignature    = errs.New("BANK_CONNECTION_SIGNATURE", "this key needs signed requests: add the signing key, and upload its public key to the key in Revolut")
	ErrConnectionIPNotAllowed = errs.New("BANK_CONNECTION_IP_NOT_ALLOWED", "the key only allows certain IP addresses; add the server's or remove the limit")
	ErrConnectionClock        = errs.New("BANK_CONNECTION_CLOCK", "Revolut refused the time of the request; the server's clock is off")
	// ErrConnectionKeyUnreadable: the sealed key no longer opens, as when
	// the installation's secret changed.
	ErrConnectionKeyUnreadable      = errs.New("BANK_CONNECTION_KEY_UNREADABLE", "the stored key cannot be opened; paste the API key again")
	ErrConnectionSigningKeyRequired = errs.New("BANK_CONNECTION_SIGNING_KEY_REQUIRED", "make a signing key first")
)

// FeedProvider is who a live connection reads through.
type FeedProvider string

const (
	// FeedEnableBanking is a PSD2 consent given at the bank.
	FeedEnableBanking FeedProvider = "enablebanking"
	// FeedRevolut is a Revolut Business API key, with a signing key when
	// Revolut wants its requests signed.
	FeedRevolut FeedProvider = "revolut"
)

// ConnectionStatus is how a connection stands, worked out from its state.
type ConnectionStatus string

const (
	ConnectionPending ConnectionStatus = "pending"
	// ConnectionChooseAccounts: the bank gave access to accounts the shop
	// has not chosen from yet; nothing new is read until it has.
	ConnectionChooseAccounts ConnectionStatus = "choose_accounts"
	ConnectionNoAccounts     ConnectionStatus = "no_accounts"
	ConnectionLinked         ConnectionStatus = "linked"
	ConnectionFailing        ConnectionStatus = "failing"
	ConnectionExpired        ConnectionStatus = "expired"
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
	// StartFrom is the first booking day read, when the shop chose to
	// start after what the account already held; nil reads as far back
	// as a first reading goes.
	StartFrom *time.Time
}

// ExistingAccount is, on an offer, the shop's account the bank account
// would be read into, when it already holds transactions.
type ExistingAccount struct {
	AccountID   string
	AccountName string
	Span        Span
	// Overlap is the part of a first reading's period the account already
	// has transactions in; nil when none.
	Overlap *Period
	// StartAfter is the day after the account's last transaction: where a
	// reading starts when the shop chooses to skip what it already has.
	StartAfter time.Time
}

// FirstSyncFrom is the first booking day a first reading goes back to.
func FirstSyncFrom(now time.Time) time.Time { return dateOf(now.AddDate(0, 0, -firstSyncDays)) }

// Existing describes the account an offer would be read into; nil when
// that account holds no transactions.
func Existing(a Account, span Span, now time.Time) *ExistingAccount {
	if span.Count == 0 || span.Last == nil {
		return nil
	}
	return &ExistingAccount{AccountID: a.ID, AccountName: a.Name, Span: span,
		Overlap: span.Overlap(FirstSyncFrom(now), now), StartAfter: span.Last.AddDate(0, 0, 1)}
}

// OfferedAccount is an account the bank gave access to, waiting for the
// shop to choose whether to read it.
type OfferedAccount struct {
	ExternalID string
	Name       string
	IBAN       string
	Currency   string
	// Existing is filled when offers are listed: the shop's account with
	// the offer's IBAN, when it already holds transactions.
	Existing *ExistingAccount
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
	// KeyEncrypted is the sealed API key of a key connection; "" while one
	// waits for the key to be made with its signing key.
	KeyEncrypted string
	// SigningKeyEncrypted is the sealed private key (PEM) a key
	// connection's requests are signed with; "" sends them unsigned. Its
	// public key is derived from it, never kept.
	SigningKeyEncrypted string
	// StateHash finds a consent being given at the bank; "" once given.
	StateHash  string
	ValidUntil *time.Time
	Accounts   []LinkedAccount
	// Offers are accounts the bank gave access to that the shop has not
	// chosen from yet.
	Offers []OfferedAccount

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

// NewSigningKeyConnection starts a Revolut connection with a signing key
// (sealed): the account holder gives its public key to Revolut when making
// the API key, then pastes that key here (ReplaceKey). Until then it is
// pending.
func NewSigningKeyConnection(tenantID, signingKeyEncrypted string, now time.Time) (*Connection, error) {
	if signingKeyEncrypted == "" {
		return nil, ErrConnectionSigningKeyRequired
	}
	return &Connection{TenantID: tenantID, Provider: FeedRevolut, BankName: revolutName,
		SigningKeyEncrypted: signingKeyEncrypted, CreatedAt: now, UpdatedAt: now}, nil
}

// SetSigningKey signs a key connection's requests with a new key (sealed)
// from now on; the next run reads it again.
func (c *Connection) SetSigningKey(signingKeyEncrypted string, now time.Time) error {
	switch {
	case c.Provider != FeedRevolut:
		return ErrConnectionWrongKind
	case signingKeyEncrypted == "":
		return ErrConnectionSigningKeyRequired
	}
	c.SigningKeyEncrypted, c.NextAttemptAt, c.UpdatedAt = signingKeyEncrypted, nil, now
	return nil
}

// RemoveSigningKey sends a key connection's requests unsigned again. One
// still waiting for its API key keeps it: it would be left with nothing.
func (c *Connection) RemoveSigningKey(now time.Time) error {
	switch {
	case c.Provider != FeedRevolut:
		return ErrConnectionWrongKind
	case c.KeyEncrypted == "":
		return ErrConnectionKeyRequired
	}
	c.SigningKeyEncrypted, c.NextAttemptAt, c.UpdatedAt = "", nil, now
	return nil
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

// expired reports a consent that ended or that the bank stopped honouring.
// A key never expires here: whatever Revolut refused it for (also the
// BANK_CONNECTION_EXPIRED older versions recorded), it is read again on
// the next run, so fixing the key in Revolut is enough.
func (c Connection) expired(now time.Time) bool {
	if c.ValidUntil != nil && !now.Before(*c.ValidUntil) {
		return true
	}
	return c.Provider != FeedRevolut && c.LastErrorCode == ErrConnectionExpired.Code()
}

// Status says how the connection stands at now.
func (c Connection) Status(now time.Time) ConnectionStatus {
	switch {
	case !c.authorised():
		return ConnectionPending
	case c.expired(now):
		return ConnectionExpired
	case len(c.Offers) > 0:
		return ConnectionChooseAccounts
	case c.Failures > 0:
		return ConnectionFailing
	case len(c.Accounts) == 0:
		return ConnectionNoAccounts
	}
	return ConnectionLinked
}

// Offer keeps the accounts the bank gave access to that the connection
// does not read yet, for the shop to choose from, and returns them.
func (c *Connection) Offer(accounts []bankfeed.Account) []OfferedAccount {
	linked := map[string]bool{}
	for _, a := range c.Accounts {
		linked[a.ExternalID] = true
	}
	c.Offers = nil
	for _, a := range accounts {
		id := strings.TrimSpace(a.ExternalID)
		if id == "" || linked[id] {
			continue
		}
		linked[id] = true
		c.Offers = append(c.Offers, OfferedAccount{ExternalID: id, Name: strings.TrimSpace(a.Name),
			IBAN: strings.TrimSpace(a.IBAN), Currency: strings.ToUpper(strings.TrimSpace(a.Currency))})
	}
	return c.Offers
}

// Choose takes the offered accounts named, in the order offered, and
// forgets the offer: the ones left out are not read.
func (c *Connection) Choose(externalIDs []string) ([]OfferedAccount, error) {
	want := map[string]bool{}
	for _, id := range externalIDs {
		want[id] = true
	}
	var out []OfferedAccount
	for _, o := range c.Offers {
		if want[o.ExternalID] {
			out = append(out, o)
			delete(want, o.ExternalID)
		}
	}
	if len(want) > 0 {
		return nil, ErrConnectionNotOffered
	}
	c.Offers = nil
	return out, nil
}

// Abandoned reports a connection to clear away: a consent started at the
// bank and never given, or one that ended, for at least after. A working
// consent being renewed, and a key without an end date, are kept.
func (c Connection) Abandoned(now time.Time, after time.Duration) bool {
	if !c.authorised() {
		started := c.UpdatedAt
		if started.IsZero() {
			started = c.CreatedAt
		}
		return !now.Before(started.Add(after))
	}
	return c.ValidUntil != nil && !now.Before(c.ValidUntil.Add(after))
}

// Due reports whether the scheduled sync should read the connection now.
func (c Connection) Due(now time.Time) bool {
	if !c.authorised() || c.expired(now) || len(c.Accounts) == 0 || len(c.Offers) > 0 {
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
// A start the shop chose bounds it: what came before is already there.
func SyncFrom(a LinkedAccount, now time.Time) time.Time {
	from := FirstSyncFrom(now)
	if a.SyncedAt != nil {
		from = dateOf(a.SyncedAt.AddDate(0, 0, -overlapDays))
	}
	if a.StartFrom != nil && a.StartFrom.After(from) {
		from = dateOf(*a.StartFrom)
	}
	return from
}

// ReportedBalance is an account's booked balance as its bank last
// reported it through a live connection.
type ReportedBalance struct {
	AmountMinor int64
	On          time.Time
}

// BalanceCheck compares the bank's reported balance with the account's
// own: its opening balance plus its transactions booked up to the same
// day. A difference points at a duplicate or a missing transaction (or an
// opening balance not set).
type BalanceCheck struct {
	Reported   ReportedBalance
	OwnMinor   int64
	Difference int64
}

// NewBalanceCheck works the difference out: own minus reported.
func NewBalanceCheck(reported ReportedBalance, own int64) BalanceCheck {
	return BalanceCheck{Reported: reported, OwnMinor: own, Difference: own - reported.AmountMinor}
}

// BalanceRepository keeps what a bank reports an account's balance is,
// and works out the account's own balance on a day.
type BalanceRepository interface {
	// SaveReportedBalance records the balance on the account's link to its
	// connection.
	SaveReportedBalance(ctx context.Context, accountID string, b ReportedBalance) error
	// ReportedBalance is nil when no connection reported one.
	ReportedBalance(ctx context.Context, accountID string) (*ReportedBalance, error)
	// SaveUnusableBalance records that the bank last gave no booked
	// balance, only these types (#328); the balance it reported before is
	// dropped. SaveReportedBalance clears them.
	SaveUnusableBalance(ctx context.Context, accountID string, types []string) error
	// UnusableBalanceTypes are the types of the bank's last balances when
	// none was booked; empty otherwise.
	UnusableBalanceTypes(ctx context.Context, accountID string) ([]string, error)
	// StatementBalance is the opening balance plus the transactions booked
	// up to and including on.
	StatementBalance(ctx context.Context, accountID string, on time.Time) (int64, error)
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
	// SaveOffers replaces the accounts the connection offers to choose
	// from (none clears them).
	SaveOffers(ctx context.Context, connectionID string, offers []OfferedAccount) error
	// ListAll lists every shop's connections, authorised or not.
	ListAll(ctx context.Context) ([]Connection, error)
}
