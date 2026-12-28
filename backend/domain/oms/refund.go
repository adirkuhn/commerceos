package oms

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// RefundState is whether the customer was paid back for a refund.
type RefundState string

const (
	// RefundStateOpen: the customer is still owed the amount.
	RefundStateOpen RefundState = "open"
	// RefundStatePaid: the amount was paid back (PaidOn says when).
	RefundStatePaid RefundState = "paid"
)

// MaxRefundReferenceLength caps SalesOrderRefund.Reference (the database
// checks the same).
const MaxRefundReferenceLength = 200

var (
	ErrSalesOrderRefundNotFound = errs.New("SALES_ORDER_REFUND_NOT_FOUND", "refund not found on this sales order")
	ErrRefundPaidOnRequired     = errs.New("REFUND_PAID_ON_REQUIRED", "the date the refund was paid back is required")
	ErrRefundPaidOnInFuture     = errs.New("REFUND_PAID_ON_IN_FUTURE", "the date the refund was paid back can't be in the future")
	ErrRefundReferenceTooLong   = errs.New("REFUND_REFERENCE_TOO_LONG", "the refund reference is at most 200 characters")
)

// SalesOrderRefund is one refunded part of an order line (#295): what the
// customer is owed back for it and whether that was paid. A refund in
// picking or packing makes one (SourceChangeID is that staged change, so
// replaying it never makes a second); the line keeps its refunded totals
// as well. Quantity is in the line's units, AmountMinorUnits what the
// customer gets back with VAT, in CurrencyCode.
//
// InvoiceID, CreditNoteID and InvoicePaymentID link it to the invoicing
// documents that record it; nil until invoicing fills them in.
// AfterInvoiceIssued: recorded once the invoice was issued, so not in its
// lines but a credit note's to credit (see refund_credit.go).
type SalesOrderRefund struct {
	ID                 string
	TenantID           string
	SalesOrderID       string
	LineItemID         *string
	ItemName           string
	Quantity           int64
	// AmountMinorUnits is the money paid back, VAT included: what its
	// route sends and the invoice's negative payment records.
	// GoodsMinorUnits is the value of the items it gives back, what an
	// invoice or credit note credits; it is more than AmountMinorUnits
	// when items added with a price came off the refund (#335), else the
	// same.
	AmountMinorUnits   int64
	GoodsMinorUnits    int64
	CurrencyCode       string
	State              RefundState
	Reason             string
	PaidOn             *time.Time
	Reference          string
	SourceChangeID     *string
	InvoiceID          *string
	CreditNoteID       *string
	InvoicePaymentID   *string
	AfterInvoiceIssued bool
	CreatedAt          time.Time

	// Paying it back through a route (refund_dispatch.go). Route is the
	// RefundRoute key, "" when the order has none. Attempts counts sends,
	// Retries the times staff chose "Try again" (a new idempotency key).
	// LastError is the route's last answer, never dropped.
	// ChannelRefundReference is the route's own refund id once matched or
	// confirmed, ChannelAmountMinorUnits the amount it confirmed.
	// IgnoredChannelRefunds are route refunds staff confirmed are not this
	// one. ClaimToken/ClaimedUntil hold it for one worker; NotBefore is
	// when the job may take it again. DispatchNote is staff's reason to
	// dismiss or undo. SendMode is how staff chose to send it to its
	// route (refund_staff_send.go), "" when they did not: then the
	// route's own policy decides. RecheckDueAt is when a refund paid
	// automatically is read again in its route (refund_recheck.go), nil
	// when it is not; RecheckedAt when that was done.
	Route                   string
	DispatchState           DispatchState
	Attempts                int
	Retries                 int
	LastError               string
	LastAttemptAt           *time.Time
	LastCheckedAt           *time.Time
	CheckOutcome            CheckOutcome
	ChannelRefundReference  string
	ChannelAmountMinorUnits *int64
	IgnoredChannelRefunds   []string
	ClaimToken              string
	ClaimedUntil            *time.Time
	NotBefore               *time.Time
	DispatchNote            string
	SendMode                RefundSendMode
	RecheckDueAt            *time.Time
	RecheckedAt             *time.Time
}

// Goods is the value of the items the refund gives back: GoodsMinorUnits,
// or AmountMinorUnits for one recorded before the two were kept apart
// (#335), when they were always the same.
func (r SalesOrderRefund) Goods() int64 {
	if r.GoodsMinorUnits == 0 {
		return r.AmountMinorUnits
	}
	return r.GoodsMinorUnits
}

// IsOpen reports whether the customer is still owed this refund.
func (r SalesOrderRefund) IsOpen() bool { return r.State == RefundStateOpen }

// RefundPayment is staff's "paid back on this day, with this reference".
type RefundPayment struct {
	PaidOn    time.Time
	Reference string
}

// Validate checks a payment against today (only the date counts).
func (p RefundPayment) Validate(today time.Time) error {
	if p.PaidOn.IsZero() {
		return ErrRefundPaidOnRequired
	}
	if dateOnly(p.PaidOn).After(dateOnly(today)) {
		return ErrRefundPaidOnInFuture
	}
	if len([]rune(strings.TrimSpace(p.Reference))) > MaxRefundReferenceLength {
		return ErrRefundReferenceTooLong
	}
	return nil
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// MarkPaid records the refund paid back. A refund paid already is left as
// it is and reports false, so marking it twice changes nothing.
func (r *SalesOrderRefund) MarkPaid(p RefundPayment) bool {
	if !r.IsOpen() {
		return false
	}
	paidOn := dateOnly(p.PaidOn)
	r.State, r.PaidOn, r.Reference = RefundStatePaid, &paidOn, strings.TrimSpace(p.Reference)
	r.DispatchState, r.CheckOutcome = DispatchPaidByHand, CheckNone
	r.ClaimToken, r.ClaimedUntil, r.NotBefore = "", nil, nil
	return true
}

// SalesOrderRefunds are an order's refunds, oldest first.
type SalesOrderRefunds []SalesOrderRefund

// OpenMinorUnits is what the customer is still owed back.
func (rs SalesOrderRefunds) OpenMinorUnits() int64 {
	var sum int64
	for _, r := range rs {
		if r.IsOpen() {
			sum += r.AmountMinorUnits
		}
	}
	return sum
}

// HasOpen reports whether any refund is still to be paid back.
func (rs SalesOrderRefunds) HasOpen() bool {
	for _, r := range rs {
		if r.IsOpen() {
			return true
		}
	}
	return false
}

// SalesOrderRefundRepository stores refunds. Every method runs in the
// caller's tenant.WithTenant transaction.
type SalesOrderRefundRepository interface {
	// Create stores a refund. A refund for a SourceChangeID that has one
	// already is not stored again: created is false and r is left as is.
	Create(ctx context.Context, r *SalesOrderRefund) (created bool, err error)
	// ListBySalesOrder is the order's refunds, oldest first.
	ListBySalesOrder(ctx context.Context, salesOrderID string) (SalesOrderRefunds, error)
	// FindByID is one refund; ErrSalesOrderRefundNotFound when there is
	// none.
	FindByID(ctx context.Context, refundID string) (*SalesOrderRefund, error)
	// FindForUpdate is one refund of the order, locked for the
	// transaction; ErrSalesOrderRefundNotFound when the order has no such
	// refund.
	FindForUpdate(ctx context.Context, salesOrderID, refundID string) (*SalesOrderRefund, error)
	// SavePayment stores the refund's state, paid date and reference.
	SavePayment(ctx context.Context, r SalesOrderRefund) error
	// OpenMinorUnitsBySalesOrder is what each order still owes back, for
	// the orders that owe anything.
	OpenMinorUnitsBySalesOrder(ctx context.Context, salesOrderIDs []string) (map[string]int64, error)
}

var (
	// ErrRefundPaymentLinked: an invoice payment records one refund at
	// most (the database holds it).
	ErrRefundPaymentLinked = errs.New("SALES_ORDER_REFUND_PAYMENT_LINKED", "this invoice payment already records another refund")
)

// SalesOrderRefundLinks links refunds to the invoicing documents that
// record them (#295): the order's invoice, made net of them, and the
// negative invoice payment that records one paid back. A link names only a
// document of the refund's own shop. Every method runs in the caller's
// tenant.WithTenant transaction.
type SalesOrderRefundLinks interface {
	// ListBySalesOrder is the order's refunds, oldest first.
	ListBySalesOrder(ctx context.Context, salesOrderID string) (SalesOrderRefunds, error)
	// FindByID is one refund; ErrSalesOrderRefundNotFound when there is
	// none.
	FindByID(ctx context.Context, refundID string) (*SalesOrderRefund, error)
	// LinkInvoice links the order's refunds that name no invoice yet to
	// invoiceID, and returns the ids of those it linked.
	LinkInvoice(ctx context.Context, salesOrderID, invoiceID string) ([]string, error)
	// LinkPayment links the refund to paymentID, a payment of the
	// refund's invoice. false: the refund has a payment already, names
	// no invoice, or paymentID is not a payment of its invoice.
	// ErrRefundPaymentLinked when the payment records another refund.
	LinkPayment(ctx context.Context, refundID, paymentID string) (bool, error)
	// UnlinkPayment takes paymentID off the refund that links it, and
	// returns that refund's id; "" when none does.
	UnlinkPayment(ctx context.Context, paymentID string) (string, error)
}
