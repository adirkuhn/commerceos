// Package bankfeed is the port to live bank links: providers that hand over
// a bank account's transactions without a statement file. A consent link
// (PSD2, through a licensed provider) sends the user to their bank to
// authorise access; a key link reads an account with an API key its holder
// created. Both deliver the same neutral Transaction, which the bank
// import stores like a statement line.
//
// The errors here are plain sentinels: the application layer maps them to
// coded errors for the API.
package bankfeed

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrOff reports that live bank links are switched off on this
	// installation. They are off until an administrator switches them on.
	ErrOff = errors.New("bank links are switched off")
	// ErrNotConfigured reports a provider without its credentials.
	ErrNotConfigured = errors.New("the bank link provider is not set up")
	// ErrExpired reports a consent the bank or provider no longer
	// honours: the user has to authorise again.
	ErrExpired = errors.New("the bank link has expired")
	// ErrKeyRejected reports an API key the bank does not accept: wrong,
	// revoked or past its expiry date. It has to be replaced.
	ErrKeyRejected = errors.New("the bank does not accept the API key")
	// ErrPermission reports a key the bank accepts that lacks a permission
	// the link needs.
	ErrPermission = errors.New("the API key lacks a permission")
	// ErrSignature reports requests the bank wants signed, or whose
	// signature it could not verify with the public key it has.
	ErrSignature = errors.New("the bank refused the request signature")
	// ErrIPNotAllowed reports a key limited to IP addresses this server
	// does not call from.
	ErrIPNotAllowed = errors.New("the API key does not allow this server's IP address")
	// ErrClock reports a request time the bank finds too far from its own.
	ErrClock = errors.New("the bank refused the request time")
	// ErrRateLimited reports the bank's or provider's limit on fetches;
	// try again hours later.
	ErrRateLimited = errors.New("the bank allows no more fetches for now")
	// ErrFailed reports any other failure of the provider.
	ErrFailed = errors.New("the bank link failed")
	// ErrAmount reports an amount the provider sent that is not a
	// decimal with at most two places.
	ErrAmount = errors.New("the bank sent an amount that cannot be read")
)

// Transaction is one booked bank transaction, as a provider reports it.
type Transaction struct {
	// ExternalID is the provider's id for it, stable across fetches; the
	// import uses it to skip a transaction it already has.
	ExternalID  string
	BookingDate time.Time
	// ValueDate is nil when the provider does not give one.
	ValueDate *time.Time
	// AmountMinor is signed: positive is money in, negative money out
	// (fees included).
	AmountMinor int64
	Currency    string
	// CounterpartyName and CounterpartyIBAN are the other side: the payer
	// of money in, the payee of money out. Either may be empty.
	CounterpartyName string
	CounterpartyIBAN string
	// Description is the free text (remittance information).
	Description string
	// Code is the bank's transaction code, such as "RCDT ESCT" or
	// "CARD_PAYMENT"; informative only.
	Code string
}

// Account is a bank account a link can read.
type Account struct {
	// ExternalID addresses the account at the provider.
	ExternalID string
	IBAN       string
	Currency   string
	Name       string
}

// Bank is a bank a consent link can connect to.
type Bank struct {
	Name    string
	Country string
	Logo    string
	// MaxConsent is the longest the bank honours an authorisation.
	MaxConsent time.Duration
}

// Authorization asks a user's bank for access to their accounts.
type Authorization struct {
	Bank, Country string
	// State comes back on the redirect, to find the pending link again.
	State       string
	RedirectURL string
	ValidUntil  time.Time
}

// Session is an authorised access to the user's accounts.
type Session struct {
	ID         string
	ValidUntil time.Time
	Accounts   []Account
}

// Feed reads an account's booked transactions from a day on, oldest first.
type Feed interface {
	Transactions(ctx context.Context, accountID string, since time.Time) ([]Transaction, error)
}

// Balance is an account's booked balance as the bank reports it.
type Balance struct {
	AmountMinor int64
	Currency    string
	// On is the day the balance is for: the transactions booked up to
	// and including it.
	On time.Time
	// Types are, when ok is false, the balance types the bank gave, none
	// of them booked (#328): available or expected balances hold pending
	// items, so they are never compared with booked transactions.
	Types []string
}

// BalanceFeed is a feed that also reports an account's booked balance;
// ok is false when the bank gives none.
type BalanceFeed interface {
	Balance(ctx context.Context, accountID string) (b Balance, ok bool, err error)
}

// ConsentLink is a provider the user authorises at their bank.
type ConsentLink interface {
	Feed
	// Banks lists the banks of a country business accounts can connect.
	Banks(ctx context.Context, country string) ([]Bank, error)
	// Authorize starts the authorisation and returns where to send the
	// user.
	Authorize(ctx context.Context, a Authorization) (string, error)
	// Session completes it with the code the bank redirected back with.
	Session(ctx context.Context, code string) (Session, error)
	// Close ends a session, closing the consent at the bank where it can.
	Close(ctx context.Context, sessionID string) error
}

// KeyAccess is what a key link reads with.
type KeyAccess struct {
	// Key is the API key the account holder made.
	Key string
	// SigningKey is the PEM private key (PKCS#8, Ed25519) every request is
	// signed with; empty sends requests unsigned.
	SigningKey string
}

// KeyLink is a provider read with the account holder's own API key.
type KeyLink interface {
	Accounts(ctx context.Context, access KeyAccess) ([]Account, error)
	// Feed reads with the key.
	Feed(access KeyAccess) Feed
}

// ErrPayeeRefused reports a payee the bank would not take as a
// counterparty (a payment's name, IBAN or BIC it refused); a PayeeError
// says which payment.
var ErrPayeeRefused = errors.New("the bank refused the payee")

// ErrDraftRefused reports a payment draft the bank refused.
var ErrDraftRefused = errors.New("the bank refused the payment draft")

// DraftPayment is one payment of a payment draft, to a company.
type DraftPayment struct {
	Name, IBAN, BIC string
	AmountMinor     int64
	Currency        string
	// Reference is what the payee sees with the money.
	Reference string
}

// Draft is a set of payments put at the bank for the account holder to
// check and send there; nothing is paid until they do.
type Draft struct {
	// Title names the draft. A draft still waiting at the bank with the
	// same title is taken instead of making another, so sending the same
	// draft twice leaves one.
	Title string
	// AccountID is the provider's id of the account that pays.
	AccountID string
	// Date is when the payments are meant to go; zero leaves it open.
	Date     time.Time
	Payments []DraftPayment
}

// PayeeError tells which payment's payee the bank refused.
type PayeeError struct {
	// Index is the payment's place in Draft.Payments.
	Index int
	Err   error
}

func (e *PayeeError) Error() string { return e.Err.Error() }
func (e *PayeeError) Unwrap() error { return e.Err }

// DraftLink puts payment drafts at the bank with a key.
type DraftLink interface {
	// CreateDraft finds or makes each payment's payee at the bank, then
	// the draft, and returns the draft's id.
	CreateDraft(ctx context.Context, access KeyAccess, d Draft) (string, error)
}

// ParseAmount reads a provider's decimal amount ("250.00", "-25.5",
// "9.1", "-22.270") as signed cents. More than two decimal places are
// accepted only when the extra ones are zero.
func ParseAmount(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 {
		if strings.Trim(frac[2:], "0") != "" {
			return 0, ErrAmount
		}
		frac = frac[:2]
	}
	if whole == "" || strings.ContainsAny(whole+frac, "+-eE") {
		return 0, ErrAmount
	}
	frac += strings.Repeat("0", 2-len(frac))
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e13 {
		return 0, ErrAmount
	}
	f, err := strconv.ParseUint(frac, 10, 8)
	if err != nil {
		return 0, ErrAmount
	}
	minor := w*100 + int64(f)
	if neg {
		minor = -minor
	}
	return minor, nil
}

// DateOf is t's calendar day at midnight UTC.
func DateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// CompactSpaces turns runs of white space into one space and trims.
func CompactSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }
