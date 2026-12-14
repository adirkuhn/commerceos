package workflows

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrRuleWalkInNameInvalid      = errs.New("ORDER_RULE_WALK_IN_NAME_INVALID", "the name for a sale without a customer is one line of at most 100 characters")
	ErrRulePaymentAccountRequired = errs.New("ORDER_RULE_PAYMENT_ACCOUNT_REQUIRED", "pick the account a payment method is paid into")
	ErrRulePaymentMethodTwice     = errs.New("ORDER_RULE_PAYMENT_METHOD_TWICE", "a payment method is paid into one account")
	ErrRulePaymentAccountNotFound = errs.New("ORDER_RULE_PAYMENT_ACCOUNT_NOT_FOUND", "that account does not exist")
	// ErrRuleNoPaymentAccount: a rule settles an order whose payment
	// method has no account to book the payment on.
	ErrRuleNoPaymentAccount = errs.New("ORDER_RULE_NO_PAYMENT_ACCOUNT", "no account is set for this payment method: set one under the order rules' settings")
	// ErrRulePaymentAccountNotBooked: the account a payment method is paid
	// into has no ledger account yet (the chart is not set up).
	ErrRulePaymentAccountNotBooked = errs.New("ORDER_RULE_PAYMENT_ACCOUNT_NOT_BOOKED", "the account for this payment method is not in the bookkeeping yet")
)

const maxWalkInName = 100

// RuleSettings are the shop's settings for every order rule.
type RuleSettings struct {
	// WalkInName is who the invoice a rule makes is addressed to when its
	// order has no customer and no billing name -- a sale at the till. ""
	// is the standard name in the invoice's language.
	WalkInName string
	// PaymentAccounts are the financial accounts each payment method is
	// paid into, where a settling rule books the payment.
	PaymentAccounts []PaymentAccount
}

// PaymentAccount is the financial account (domain/banking) orders paid by
// PaymentMethod, as orders store it, are paid into.
type PaymentAccount struct {
	PaymentMethod string
	AccountID     string
}

// NewRuleSettings checks and tidies the settings: one line names, a
// payment method at most once, whatever its case.
func NewRuleSettings(walkInName string, accounts []PaymentAccount) (RuleSettings, error) {
	name := strings.TrimSpace(walkInName)
	if utf8.RuneCountInString(name) > maxWalkInName || strings.ContainsAny(name, "\r\n") {
		return RuleSettings{}, ErrRuleWalkInNameInvalid
	}
	out := RuleSettings{WalkInName: name, PaymentAccounts: []PaymentAccount{}}
	for _, a := range accounts {
		method, account := strings.TrimSpace(a.PaymentMethod), strings.TrimSpace(a.AccountID)
		if !validPaymentMethod(method) {
			return RuleSettings{}, ErrRuleBadPayment
		}
		if account == "" {
			return RuleSettings{}, ErrRulePaymentAccountRequired
		}
		if _, taken := out.AccountFor(method); taken {
			return RuleSettings{}, ErrRulePaymentMethodTwice
		}
		out.PaymentAccounts = append(out.PaymentAccounts, PaymentAccount{PaymentMethod: method, AccountID: account})
	}
	return out, nil
}

// AccountFor is the account orders paid by method are paid into.
func (s RuleSettings) AccountFor(method string) (string, bool) {
	method = strings.TrimSpace(method)
	i := slices.IndexFunc(s.PaymentAccounts, func(a PaymentAccount) bool { return strings.EqualFold(a.PaymentMethod, method) })
	if i < 0 {
		return "", false
	}
	return s.PaymentAccounts[i].AccountID, true
}

// PaymentBooking is where a settling rule books an order's payment: the
// payment method's financial account and the ledger account it is booked
// on (nil until the shop's chart is set up).
type PaymentBooking struct {
	AccountID       string
	LedgerAccountID *string
}

// RuleSettingsRepository stores the shop's RuleSettings, in the tenant's
// transaction.
type RuleSettingsRepository interface {
	// RuleSettings is the shop's; the zero settings when never saved.
	RuleSettings(ctx context.Context) (RuleSettings, error)
	// SaveRuleSettings replaces them; ErrRulePaymentAccountNotFound when
	// an account is not the shop's.
	SaveRuleSettings(ctx context.Context, s RuleSettings) error
	// PaymentBookingFor is where orders paid by method are booked;
	// ErrRuleNoPaymentAccount when the method has no account.
	PaymentBookingFor(ctx context.Context, method string) (*PaymentBooking, error)
}
