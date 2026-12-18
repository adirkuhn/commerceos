// Package paymentmethods is a shop's payment methods: each code its orders
// carry, per channel, with the name the shop gives it, its kind, and where
// its money goes -- the financial account (domain/bank) it is paid into,
// or nowhere at checkout (bank transfer, cash on delivery). Recording an
// order's payment books it on that account.
package paymentmethods

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrInvalid           = errs.New("PAYMENT_METHOD_INVALID", "a payment method is a channel and a code of at most 100 characters")
	ErrNameInvalid       = errs.New("PAYMENT_METHOD_NAME_INVALID", "a payment method's name is one line of at most 100 characters")
	ErrKindInvalid       = errs.New("PAYMENT_METHOD_KIND_INVALID", "that is not a kind of payment method")
	ErrAccountAndNotPaid = errs.New("PAYMENT_METHOD_ACCOUNT_AND_NOT_PAID", "a payment method not paid at checkout is paid into no account")
	ErrAccountNotFound   = errs.New("PAYMENT_METHOD_ACCOUNT_NOT_FOUND", "that account does not exist")
	ErrNotFound          = errs.New("PAYMENT_METHOD_NOT_FOUND", "no order carries that payment method and it is not set")
	ErrTwice             = errs.New("PAYMENT_METHOD_TWICE", "a payment method is set once per channel")
	// ErrNoAccount: an order's payment is recorded while its method has
	// no account to book it on.
	ErrNoAccount = errs.New("PAYMENT_METHOD_NO_ACCOUNT", "no account is set for this payment method: set one under Settings, Payment methods")
	// ErrAccountNotBooked: the method's account has no ledger account yet
	// (the chart is not set up).
	ErrAccountNotBooked = errs.New("PAYMENT_METHOD_ACCOUNT_NOT_BOOKED", "the account for this payment method is not in the bookkeeping yet")
)

const (
	maxCode = 100
	maxName = 100
)

// Kind is what sort of payment a method is.
type Kind string

const (
	KindNone         Kind = ""
	KindCardOnline   Kind = "card_online"
	KindCash         Kind = "cash"
	KindBankTransfer Kind = "bank_transfer"
	KindPayLater     Kind = "pay_later"
	KindVoucher      Kind = "voucher"
)

// Kinds are the kinds a method can be, but none.
var Kinds = []Kind{KindCardOnline, KindCash, KindBankTransfer, KindPayLater, KindVoucher}

// Channels are where orders come from (domain/integrations
// SalesOrderOrigin): a code means a different thing per channel.
var Channels = []string{"pos", "manual", "woocommerce", "bol", "whatsapp", "internal"}

// Method is one payment method of the shop's: Code as orders of Channel
// carry it, matched whatever its case.
type Method struct {
	Channel string
	Code    string
	// Name is the shop's for it; "" shows the title orders carry.
	Name string
	Kind Kind
	// AccountID is the financial account it is paid into; nil when not
	// set or not paid at checkout.
	AccountID         *string
	NotPaidAtCheckout bool
}

// New checks and tidies a method.
func New(channel, code, name string, kind Kind, accountID *string, notPaidAtCheckout bool) (Method, error) {
	channel, code, name = strings.TrimSpace(channel), strings.TrimSpace(code), strings.TrimSpace(name)
	if !slices.Contains(Channels, channel) || code == "" || utf8.RuneCountInString(code) > maxCode || strings.ContainsAny(code, "\r\n") {
		return Method{}, ErrInvalid
	}
	if utf8.RuneCountInString(name) > maxName || strings.ContainsAny(name, "\r\n") {
		return Method{}, ErrNameInvalid
	}
	if kind != KindNone && !slices.Contains(Kinds, kind) {
		return Method{}, ErrKindInvalid
	}
	if accountID != nil {
		if id := strings.TrimSpace(*accountID); id != "" {
			accountID = &id
		} else {
			accountID = nil
		}
	}
	if accountID != nil && notPaidAtCheckout {
		return Method{}, ErrAccountAndNotPaid
	}
	return Method{Channel: channel, Code: code, Name: name, Kind: kind, AccountID: accountID, NotPaidAtCheckout: notPaidAtCheckout}, nil
}

// Key is the method's identity: its channel and its code in lower case.
func (m Method) Key() string { return KeyOf(m.Channel, m.Code) }

// KeyOf is the Key of code in channel.
func KeyOf(channel, code string) string {
	return strings.TrimSpace(channel) + "\x00" + strings.ToLower(strings.TrimSpace(code))
}

// Seen is a method the shop's orders carry: how many, the title the last
// one had and when.
type Seen struct {
	Channel  string
	Code     string
	Title    string
	Orders   int
	LastSeen time.Time
}

// RecentOrder is one of the last orders paid by a method.
type RecentOrder struct {
	ID         string
	Number     string
	OccurredAt time.Time
	TotalMinor int64
	Currency   string
}

// Account is a financial account a method can be paid into, with the
// code of the ledger account it is booked on (nil until the chart is set
// up).
type Account struct {
	ID         string
	Name       string
	Kind       string
	Provider   string
	Active     bool
	LedgerCode *string
}

// Suggestion is where a method's money most likely goes.
type Suggestion struct {
	AccountID         *string
	NotPaidAtCheckout bool
}

// Suggest is where the money of code in channel most likely goes, by the
// code alone: Stripe and Revolut gateways into the shop's one account of
// that provider, cash into its one cash account, bank transfer, cash on
// delivery and cheque not at checkout. Nil when nothing fits, or more than
// one account does.
func Suggest(channel, code string, accounts []Account) *Suggestion {
	c := strings.ToLower(strings.TrimSpace(code))
	switch {
	case c == "bacs" || c == "cod" || c == "cheque":
		return &Suggestion{NotPaidAtCheckout: true}
	case strings.HasPrefix(c, "stripe"):
		return only(accounts, func(a Account) bool { return a.Provider == "stripe" })
	case strings.HasPrefix(c, "revolut_"):
		return only(accounts, func(a Account) bool { return a.Provider == "revolut" })
	case c == "cash":
		return only(accounts, func(a Account) bool { return a.Kind == "cash" })
	}
	return nil
}

func only(accounts []Account, fits func(Account) bool) *Suggestion {
	var id *string
	for _, a := range accounts {
		if !a.Active || !fits(a) {
			continue
		}
		if id != nil {
			return nil
		}
		id = &a.ID
	}
	if id == nil {
		return nil
	}
	return &Suggestion{AccountID: id}
}

// Booking is where an order paid by a method is booked: the method's
// account and its ledger account (nil until the chart is set up), or
// nowhere when the method is not paid at checkout.
type Booking struct {
	// Name is the shop's for the method; "" when it gave none. Set with
	// ErrNoAccount too, when the method is set without an account.
	Name              string
	AccountID         string
	LedgerAccountID   *string
	NotPaidAtCheckout bool
}

// Repository stores the shop's methods, in the tenant's transaction.
type Repository interface {
	// Methods are those the shop set, by channel and code.
	Methods(ctx context.Context) ([]Method, error)
	// Seen are the methods the shop's orders carry, read from the orders;
	// Code "" counts the orders of a channel that carry none.
	Seen(ctx context.Context) ([]Seen, error)
	// Recent are the last n orders of channel paid by code, newest first.
	Recent(ctx context.Context, channel, code string, n int) ([]RecentOrder, error)
	// Accounts are the shop's financial accounts with their ledger code.
	Accounts(ctx context.Context) ([]Account, error)
	// Save adds or replaces each method, by its Key;
	// ErrAccountNotFound when an account is not the shop's.
	Save(ctx context.Context, methods []Method) error
	// Remove forgets each method, by its Key: it is as if never saved.
	Remove(ctx context.Context, methods []Method) error
	// MethodFor is the method of code in channel as the shop set it; nil
	// when not set.
	MethodFor(ctx context.Context, channel, code string) (*Method, error)
	// BookingFor is where orders of channel paid by code are booked;
	// ErrNoAccount when the method is not set to an account or not paid
	// at checkout.
	BookingFor(ctx context.Context, channel, code string) (Booking, error)
}
