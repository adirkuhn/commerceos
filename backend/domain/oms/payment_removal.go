package oms

import (
	"errors"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Removing an order's payment (#282) is the reverse of marking it paid:
// the paid date and the parts that paid it go, and the order waits for
// its payment again. The invoice payment the order's payment was recorded
// as goes with it (and the other way round), so the order and its invoice
// keep telling the same story.
var (
	// ErrPaymentRemovalNotPaid: the order has no payment to remove.
	ErrPaymentRemovalNotPaid = errs.New("SALES_ORDER_PAYMENT_NOT_PAID", "this sales order is not paid: there is no payment to remove")
	// ErrPaymentRemovalRefunded: money went back, so the payment did
	// happen; a credit note or refund corrects it.
	ErrPaymentRemovalRefunded = errs.New("SALES_ORDER_PAYMENT_REFUNDED", "this sales order is refunded or partially refunded: use a credit note or a refund instead of removing its payment")
	// ErrPaymentRemovalCancelled: a cancelled or failed order is not
	// waiting for its payment, so it cannot go back to waiting for it.
	ErrPaymentRemovalCancelled = errs.New("SALES_ORDER_PAYMENT_CANCELLED", "this sales order is cancelled or failed: refund it instead of removing its payment")
	// ErrPaymentRemovalChannel: the channel the order came from keeps its
	// payment status; its next sync would mark it paid again.
	ErrPaymentRemovalChannel = errs.New("SALES_ORDER_PAYMENT_CHANNEL_OWNED", "WooCommerce keeps this order's payment status and would mark it paid again: change the payment in WooCommerce")
	// ErrPaymentRemovalBanked: the invoice payment is matched to a bank
	// transaction; unmatching it there comes first.
	ErrPaymentRemovalBanked = errs.New("SALES_ORDER_PAYMENT_BANK_MATCHED", "the invoice payment is matched to a bank transaction: unmatch it in the bank first")
	// ErrPaymentRemovalLocked: the payment is dated in a filed VAT period,
	// a closed year or before the books start.
	ErrPaymentRemovalLocked = errs.New("SALES_ORDER_PAYMENT_LOCKED", "the payment is dated in a filed VAT period or a locked books period: it cannot be removed")
	// ErrPaymentRemovalPaidByInvoice: the order was paid because its
	// invoice was; the invoice's payment is the one to remove.
	ErrPaymentRemovalPaidByInvoice = errs.New("SALES_ORDER_PAYMENT_PAID_BY_INVOICE", "this sales order was paid through its invoice: remove the payment on the invoice instead")
)

// IsPaymentRemovalRefusal says err is one of the refusals above: what
// both entry points (the order, the invoice) answer as a conflict.
func IsPaymentRemovalRefusal(err error) bool {
	for _, r := range []error{ErrPaymentRemovalNotPaid, ErrPaymentRemovalRefunded, ErrPaymentRemovalCancelled, ErrPaymentRemovalChannel,
		ErrPaymentRemovalBanked, ErrPaymentRemovalLocked, ErrPaymentRemovalPaidByInvoice} {
		if errors.Is(err, r) {
			return true
		}
	}
	return false
}

// PaymentRemovalFacts is what deciding on a payment removal needs to know
// beyond the order itself.
type PaymentRemovalFacts struct {
	// ChannelOwnsPayment: the order's channel keeps its payment status
	// (integrations.Origin.OwnsPaymentStatus).
	ChannelOwnsPayment bool
	// PaidByInvoice: the order's latest payment activity says its invoice
	// paid it (LastPaidByInvoice).
	PaidByInvoice bool
	// Banked: an invoice payment that would go with it is matched to a
	// bank transaction.
	Banked bool
	// Locked: the order's paid date or an invoice payment that would go
	// with it is in a locked period.
	Locked bool
}

// CanRemovePayment decides whether the order's payment may be removed.
// The refusals come in the order the shop would fix them.
func (o SalesOrder) CanRemovePayment(f PaymentRemovalFacts) error {
	switch o.Status {
	case SalesOrderStatusRefunded, SalesOrderStatusPartiallyRefunded:
		return ErrPaymentRemovalRefunded
	case SalesOrderStatusCancelled, SalesOrderStatusFailed:
		return ErrPaymentRemovalCancelled
	}
	if o.PaymentStatus() != PaymentStatusPaid {
		return ErrPaymentRemovalNotPaid
	}
	switch {
	case f.ChannelOwnsPayment:
		return ErrPaymentRemovalChannel
	case f.PaidByInvoice:
		return ErrPaymentRemovalPaidByInvoice
	case f.Banked:
		return ErrPaymentRemovalBanked
	case f.Locked:
		return ErrPaymentRemovalLocked
	}
	return nil
}

// WithoutPayment is the order once its payment is removed: no paid date,
// and a status that waits for the payment -- the one CanMarkPaid accepts,
// so it can be marked paid again. An order that waited already (pending,
// on hold, awaiting payment) keeps its status; any other goes to awaiting
// payment, which keeps its stock taken.
func (o SalesOrder) WithoutPayment() SalesOrder {
	o.DatePaid = nil
	o.Payments = nil
	switch o.Status {
	case SalesOrderStatusPending, SalesOrderStatusOnHold, SalesOrderStatusAwaitingPayment:
	default:
		o.Status = SalesOrderStatusAwaitingPayment
	}
	return o
}
