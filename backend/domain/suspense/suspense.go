// Package suspense explains the suspense account: what waits on it to be
// classified. Money in or out on the bank that nothing is matched with
// waits there, and so does a payment recorded on a sales invoice or an
// incoming document that no bank transaction carries yet. What neither
// explains -- a purchase line without a category, a manual entry -- is
// "other", read on the account's own lines.
package suspense

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrPaymentKind     = errs.New("SUSPENSE_PAYMENT_KIND", "the payment kind is invoice or incoming")
	ErrPaymentNotFound = errs.New("SUSPENSE_PAYMENT_NOT_FOUND", "there is no payment waiting for its bank transaction with this id")
	// ErrAccountNotForPayment: the account picked holds money or is posted
	// by the books themselves (ledger.TakesPaymentElsewhere).
	ErrAccountNotForPayment = errs.New("SUSPENSE_ACCOUNT_NOT_FOR_PAYMENT",
		"a payment cannot be booked on this account: pick a private, loan, cost or other account, not a bank, cash, debtors, creditors, VAT or suspense account")
)

// PaymentKind is what a waiting payment is recorded on.
type PaymentKind string

const (
	// InvoicePayment is a payment on a sales invoice: money in (negative:
	// paid back).
	InvoicePayment PaymentKind = "invoice"
	// IncomingPayment is a payment on an incoming document: money out
	// (negative: refunded by the supplier).
	IncomingPayment PaymentKind = "incoming"
)

func (k PaymentKind) Valid() bool { return k == InvoicePayment || k == IncomingPayment }

// Payment is a payment recorded by hand (or imported) that waits on the
// suspense account for its bank transaction.
type Payment struct {
	Kind       PaymentKind
	ID         string
	DocumentID string
	// DocumentLabel is the invoice's number or the document's reference.
	DocumentLabel string
	// PartyID is the invoice's customer or the document's supplier.
	PartyID     *string
	PartyName   string
	PaidOn      time.Time
	AmountMinor int64
	Currency    string
	Note        string
}

// MoneyIn is the payment signed the way the money went: positive in,
// negative out.
func (p Payment) MoneyIn() int64 {
	if p.Kind == IncomingPayment {
		return -p.AmountMinor
	}
	return p.AmountMinor
}

// Totals counts what waits of one kind, money in positive.
type Totals struct {
	Count        int
	MoneyInMinor int64
}

// Summary is the suspense account's balance (debit positive, as in the
// journal) and what explains it: open bank transactions, waiting
// payments, and the rest.
type Summary struct {
	// AccountID is the suspense account, "" when the chart has none.
	AccountID    string
	BalanceMinor int64
	Bank         Totals
	Payments     Totals
	// OtherMinor is the part of the balance neither list explains, debit
	// positive: see the account's lines.
	OtherMinor int64
}

// NewSummary splits balance: a waiting payment received debits the
// suspense account (the debtors are credited), money in on the bank that
// is not matched credits it.
func NewSummary(balance int64, bank, payments Totals) Summary {
	return Summary{BalanceMinor: balance, Bank: bank, Payments: payments,
		OtherMinor: balance - payments.MoneyInMinor + bank.MoneyInMinor}
}

// Clear says nothing waits to be classified.
func (s Summary) Clear() bool {
	return s.BalanceMinor == 0 && s.Bank.Count == 0 && s.Payments.Count == 0
}

// Filter narrows the waiting payments.
type Filter struct {
	// Direction is "in", "out" or "" for both.
	Direction string
	// Text is found in the document's number or reference, the party's
	// name or the note.
	Text     string
	From, To *time.Time
	// Since leaves out payments before the books start: they are not on
	// the suspense account.
	Since   *time.Time
	Page    int
	PerPage int
}

// Reader reads what waits, scoped to the tenant in ctx by RLS.
type Reader interface {
	// WaitingPayments are the payments that wait for their bank
	// transaction, newest first, a page at a time, with how many there are.
	WaitingPayments(ctx context.Context, f Filter) ([]Payment, int, error)
	// WaitingPayment is one waiting payment; ErrPaymentNotFound when none.
	WaitingPayment(ctx context.Context, kind PaymentKind, id string) (Payment, error)
	// PaymentTotals counts the waiting payments on or after since (all
	// when nil).
	PaymentTotals(ctx context.Context, since *time.Time) (Totals, error)
	// BankTotals counts the bank transactions not fully matched on or
	// after since, by what is still open.
	BankTotals(ctx context.Context, since *time.Time) (Totals, error)
}
