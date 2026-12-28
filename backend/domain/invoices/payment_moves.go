package invoices

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Moving booked payments to another money account in bulk (#325): an
// import or an old payment method setting put them on the wrong one.

// MaxPaymentMoves is the most payments one preview or run takes.
const MaxPaymentMoves = 500

var (
	ErrPaymentMoveRange    = errs.New("PAYMENT_MOVE_INVALID_RANGE", "pick a payment date range: from on or before to")
	ErrPaymentMoveAccounts = errs.New("PAYMENT_MOVE_SAME_ACCOUNT", "pick two different accounts to move the payments between")
	// ErrPaymentMoveNoLedger: an account is not in the books yet.
	ErrPaymentMoveNoLedger = errs.New("PAYMENT_MOVE_ACCOUNT_NOT_BOOKED", "both accounts must be in the bookkeeping")
	ErrPaymentMoveCurrency = errs.New("PAYMENT_MOVE_CURRENCY_DIFFERS", "both accounts must be in the same currency")
	ErrPaymentMoveEmpty    = errs.New("PAYMENT_MOVE_EMPTY", "select at least one payment")
	ErrPaymentMoveTooMany  = errs.New("PAYMENT_MOVE_TOO_MANY", "at most 500 payments can be moved at once")
	// ErrPaymentInPayout: the payment is linked to a provider payout line,
	// which pays it out of that account; it stays.
	ErrPaymentInPayout = errs.New("PAYMENT_MOVE_IN_PAYOUT", "this payment is part of a provider payout on its account")
	// ErrPaymentNotOnAccount: the payment is not (any more) booked on the
	// account it is moved from -- moved already, removed or matched.
	ErrPaymentNotOnAccount = errs.New("PAYMENT_MOVE_NOT_ON_ACCOUNT", "this payment is not booked on that account (any more)")
)

// PaymentMoveFilter narrows the payments booked on an account: paid on
// From..To (both included), and when set, of orders from these channels
// and payment methods, of invoices without an order, of invoices whose
// number starts with NumberPrefix. Only payments in Currency (the
// accounts') are taken.
type PaymentMoveFilter struct {
	From, To       time.Time
	Currency       string
	Sources        []string
	PaymentMethods []string
	WithoutOrder   bool
	NumberPrefix   string
}

// Validate checks the range.
func (f PaymentMoveFilter) Validate() error {
	if f.From.IsZero() || f.To.IsZero() || f.To.Before(f.From) {
		return ErrPaymentMoveRange
	}
	return nil
}

// BookedPayment is a payment booked straight on a ledger account.
type BookedPayment struct {
	PaymentID     string
	InvoiceID     string
	InvoiceNumber string
	SalesOrderID  *string
	PaidOn        time.Time
	AmountMinor   int64
	Currency      string
	// InPayout: linked to a provider payout line.
	InPayout bool
}

// PaymentMoves are the payments booked on a ledger account and the move.
type PaymentMoves interface {
	// BookedOn lists the payments booked on the ledger account that the
	// filter takes, oldest first, at most limit; more says there were
	// more.
	BookedOn(ctx context.Context, ledgerAccountID string, f PaymentMoveFilter, limit int) (payments []BookedPayment, more bool, err error)
	// Move books the payment on to instead of from, when it is booked on
	// from and in no payout; false when it is not. Its invoice id comes
	// back for the record.
	Move(ctx context.Context, paymentID, from, to string) (invoiceID string, moved bool, err error)
	// InPayout says whether the payment is linked to a payout line.
	InPayout(ctx context.Context, paymentID string) (bool, error)
}
