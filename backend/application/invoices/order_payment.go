package invoices

//events:none the payment is recorded through RecordPayment, which raises invoices.invoice.payment_recorded; issuing through issueDraft raises invoices.invoice.issued

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The payment of an order paid at checkout, recorded on its invoice when
// the invoice is issued (#91): by hand always, by an order rule when it
// settles -- both through SettleFromOrder.

type (
	// paymentBookings is where orders of a channel paid by a method are
	// booked (domain/paymentmethods, the shop's payment methods).
	paymentBookings interface {
		BookingFor(ctx context.Context, channel, code string) (paymentmethods.Booking, error)
	}
	// orderOrigins is where an order came from (application/integrations).
	orderOrigins interface {
		Of(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error)
	}
)

// OrderPayments is what recording an order's payment on its invoice needs.
type OrderPayments struct {
	Bookings paymentBookings
	// Origins is the order's channel: the payment method is its, and the
	// payment's note names it. Nil: no channel, so no method is set.
	Origins orderOrigins
	// Locks keeps the payment out of a closed year or filed VAT period;
	// nil is no lock.
	Locks Locks
}

// WithOrderPayments records a paid order's payment on its invoice.
func (s *Service) WithOrderPayments(p OrderPayments) *Service {
	s.orderPayments = &p
	return s
}

// OrderPaymentState is whether an invoice's order payment can be recorded,
// and why not.
type OrderPaymentState string

const (
	// OrderPaymentNone: not an issued invoice made from an order.
	OrderPaymentNone OrderPaymentState = "none"
	// OrderPaymentNotPaid: the order was not paid at checkout.
	OrderPaymentNotPaid OrderPaymentState = "not_paid"
	// OrderPaymentRecorded: the invoice has a payment; none is added.
	OrderPaymentRecorded OrderPaymentState = "recorded"
	// OrderPaymentNoAccount: the order's payment method has no account.
	OrderPaymentNoAccount OrderPaymentState = "no_account"
	// OrderPaymentNotBooked: the method's account is not in the books yet.
	OrderPaymentNotBooked OrderPaymentState = "not_booked"
	// OrderPaymentDiffers: the order was paid another amount.
	OrderPaymentDiffers OrderPaymentState = "amounts_differ"
	// OrderPaymentReady: the payment can be recorded.
	OrderPaymentReady OrderPaymentState = "ready"
)

// PaidUnrecorded: the order was paid at checkout but its payment is not
// on the invoice (yet): the customer paid, only the books miss it.
func (st OrderPaymentState) PaidUnrecorded() bool {
	switch st {
	case OrderPaymentReady, OrderPaymentNoAccount, OrderPaymentNotBooked, OrderPaymentDiffers:
		return true
	}
	return false
}

// OrderPayment is the payment of an invoice's order as it would be
// recorded, or why it is not.
type OrderPayment struct {
	State OrderPaymentState
	// Method is the order's payment method as stored; Channel where the
	// order came from ("" when unknown); MethodName the shop's name for
	// the method ("" when it gave none).
	Method, Channel, MethodName string
	OrderNumber                 string
	// PaidOn, AmountMinor (the invoice's total, with what was refunded
	// before it: the customer paid the whole order) and LedgerAccountID
	// are what is recorded.
	PaidOn          time.Time
	AmountMinor     int64
	OrderTotalMinor int64
	LedgerAccountID *string
	Note            string
}

// notPaidAtCheckout are the methods an order is paid by after it is
// placed (a transfer, on delivery): not settled from the order while the
// shop set nothing for them (its payment methods decide once it did).
var notPaidAtCheckout = []string{"bacs", "cod", "cheque"}

// OrderPayment is the payment of an issued invoice's order, or why there
// is none to record: what the invoice's sheet tells the shop.
func (s *Service) OrderPayment(ctx context.Context, invoiceID string) (*OrderPayment, error) {
	var out OrderPayment
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		if inv.Status != invoices.Issued {
			out = OrderPayment{State: OrderPaymentNone}
			return nil
		}
		out, err = s.orderPayment(ctx, *inv)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("invoiceOrderPayment: %w", err)
	}
	return &out, nil
}

// PaidAtCheckout reports whether an issued invoice's order was paid at
// checkout while its payment is not recorded on it (PaidUnrecorded): such
// an invoice gets no payment reminders, the customer paid.
func (s *Service) PaidAtCheckout(ctx context.Context, invoiceID string) (bool, error) {
	p, err := s.OrderPayment(ctx, invoiceID)
	if err != nil {
		return false, fmt.Errorf("invoicePaidAtCheckout: %w", err)
	}
	return p.State.PaidUnrecorded(), nil
}

// orderPayment works out inv's order payment, issued or about to be.
func (s *Service) orderPayment(ctx context.Context, inv invoices.Invoice) (OrderPayment, error) {
	if inv.SalesOrderID == nil || inv.External || inv.IsCreditNote() || s.orderPayments == nil {
		return OrderPayment{State: OrderPaymentNone}, nil
	}
	order, err := s.orders.FindByID(ctx, *inv.SalesOrderID)
	if errors.Is(err, oms.ErrSalesOrderNotFound) {
		return OrderPayment{State: OrderPaymentNone}, nil
	}
	if err != nil {
		return OrderPayment{}, err
	}
	items, err := s.orders.ListAllBySalesOrder(ctx, order.ID)
	if err != nil {
		return OrderPayment{}, err
	}
	// Refunds recorded after it was issued are a credit note's.
	after, err := s.refundsAfterIssue(ctx, order.ID)
	if err != nil {
		return OrderPayment{}, err
	}
	items = oms.WithoutRefunds(items, after)
	// What the invoice is to come to: the order net of what was refunded
	// before it (#295). The customer paid the whole order: that is what is
	// recorded, the refund a payment of its own once paid back. Items
	// added while picking or packing were not paid at checkout (#335):
	// they are paid with the refund they came off, or still owed.
	owed, _ := invoices.OrderBasis(inv, order.TotalMinorUnits, items)
	gross := inv.Totals().Gross
	added := oms.AddedAfterCheckoutMinorUnits(items)
	out := OrderPayment{Method: strings.TrimSpace(order.PaymentMethod), OrderNumber: order.Number,
		AmountMinor: gross + order.TotalMinorUnits - owed - added, OrderTotalMinor: order.TotalMinorUnits - added}
	if s.orderPayments.Origins != nil {
		origin, err := s.orderPayments.Origins.Of(ctx, order.ID)
		switch {
		case err == nil:
			out.Channel = string(origin.Origin)
		case !errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound):
			return OrderPayment{}, err
		}
	}
	// The shop's name for the method, for the note and the notice, in
	// every state; a method without an account still has one.
	booking, bookErr := s.orderPayments.Bookings.BookingFor(ctx, out.Channel, out.Method)
	if bookErr != nil && !errors.Is(bookErr, paymentmethods.ErrNoAccount) {
		return OrderPayment{}, bookErr
	}
	out.MethodName = booking.Name
	out.Note = paymentNote(out)
	switch {
	case receivedAny(inv.Payments):
		out.State = OrderPaymentRecorded
		return out, nil
	case order.PaymentStatus() != oms.PaymentStatusPaid || order.TotalMinorUnits <= 0:
		out.State = OrderPaymentNotPaid
		return out, nil
	}
	switch {
	case bookErr != nil && notPaidAtCheckoutMethod(out.Method):
		out.State = OrderPaymentNotPaid
		return out, nil
	case bookErr != nil:
		out.State = OrderPaymentNoAccount
		return out, nil
	case booking.NotPaidAtCheckout:
		out.State = OrderPaymentNotPaid
		return out, nil
	case booking.LedgerAccountID == nil:
		out.State = OrderPaymentNotBooked
		return out, nil
	}
	out.LedgerAccountID = booking.LedgerAccountID
	// Rounding: a cent per line, as the order's VAT was rounded per line.
	if diff := owed - gross; diff > int64(len(inv.Lines)) || -diff > int64(len(inv.Lines)) {
		out.State = OrderPaymentDiffers
		return out, nil
	}
	if out.PaidOn, err = s.orderPaidOn(ctx, *order, inv); err != nil {
		return OrderPayment{}, err
	}
	out.State = OrderPaymentReady
	return out, nil
}

// orderPaidOn is the order's paid date on the shop's calendar, else its
// order date; a date in a closed year or filed VAT period would not post,
// so the invoice's issue date is taken instead.
func (s *Service) orderPaidOn(ctx context.Context, order oms.SalesOrder, inv invoices.Invoice) (time.Time, error) {
	at := order.OccurredAt
	if order.DatePaid != nil {
		at = *order.DatePaid
	}
	day, err := shopday.Today(ctx, s.shop, at)
	if err != nil {
		return time.Time{}, err
	}
	if s.orderPayments.Locks != nil && inv.IssueDate != nil {
		lock, err := s.orderPayments.Locks.Lock(ctx)
		if err != nil {
			return time.Time{}, err
		}
		if lock.Check(day, false) != nil {
			return *inv.IssueDate, nil
		}
	}
	return day, nil
}

func notPaidAtCheckoutMethod(method string) bool {
	for _, m := range notPaidAtCheckout {
		if strings.EqualFold(m, method) {
			return true
		}
	}
	return false
}

// paymentNote says where the payment came from: "Webshop revolut_cc,
// order 29675".
func paymentNote(p OrderPayment) string {
	channel := map[string]string{string(integrationsDomain.OriginWooCommerce): "Webshop", string(integrationsDomain.OriginPOS): "Till"}[p.Channel]
	if channel == "" && p.Channel != "" {
		channel = strings.ToUpper(p.Channel[:1]) + p.Channel[1:]
	}
	method := p.Method
	if p.MethodName != "" {
		method = p.MethodName
	}
	note := strings.TrimSpace(channel + " " + method)
	if note != "" {
		note += ", "
	}
	return note + "order " + p.OrderNumber
}

// SettleFromOrder records the payment of an issued invoice's paid order:
// the invoice's total, on the order's paid date, on its payment method's
// account. An invoice that has a payment is left alone. Why it cannot is
// an error: paymentmethods.ErrNoAccount, ErrAccountNotBooked,
// invoices.ErrOrderPaymentDiffers or ErrOrderNotPaid.
func (s *Service) SettleFromOrder(ctx context.Context, invoiceID string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		if inv, err = s.lockForOrderPayment(ctx, *inv); err != nil {
			return err
		}
		if inv.Status != invoices.Issued {
			return invoices.ErrNotIssued
		}
		plan, err := s.orderPayment(ctx, *inv)
		switch {
		case err != nil:
			return err
		case plan.State == OrderPaymentRecorded:
			out = inv
			return nil
		case plan.State != OrderPaymentReady:
			return plan.why()
		}
		if _, err := s.recordPayment(ctx, invoiceID, plan.input(*inv.SalesOrderID)); err != nil {
			return err
		}
		if err := s.recordRefundPayments(ctx, invoiceID, ""); err != nil {
			return err
		}
		out, err = s.repo.Get(ctx, invoiceID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("settleInvoiceFromOrder: %w", err)
	}
	return out, nil
}

// why is why the payment cannot be recorded: paymentmethods.ErrNoAccount,
// ErrAccountNotBooked, invoices.ErrOrderPaymentDiffers or ErrOrderNotPaid.
func (p OrderPayment) why() error {
	switch p.State {
	case OrderPaymentNoAccount:
		return paymentmethods.ErrNoAccount
	case OrderPaymentNotBooked:
		return paymentmethods.ErrAccountNotBooked
	case OrderPaymentDiffers:
		return invoices.ErrOrderPaymentDiffers
	}
	return invoices.ErrOrderNotPaid
}

// input is the payment as recorded from order salesOrderID.
func (p OrderPayment) input(salesOrderID string) PaymentInput {
	return PaymentInput{
		PaidOn: p.PaidOn, AmountMinor: p.AmountMinor, Note: p.Note, LedgerAccountID: p.LedgerAccountID,
		// Recorded once: the order's payment the invoice has from another
		// source (an import) is linked instead (application/paydedupe).
		Source: &dedupe.Ref{Source: paydedupe.SourceOrder, ExternalID: salesOrderID}}
}

// IssueSettled issues a draft made from a paid order and records the
// order's payment in the same transaction, so it keeps the paid payment
// text (an order rule that settles, #121). When the payment cannot be
// recorded the invoice is issued as any other -- open, asking to be paid
// -- and unsettled says why (see SettleFromOrder); err is the issue's own
// failure, a payment that failed to save included.
func (s *Service) IssueSettled(ctx context.Context, id string) (inv *invoices.Invoice, unsettled error, err error) {
	inv, plan, err := s.issueDraft(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	switch plan.State {
	case OrderPaymentReady, OrderPaymentRecorded:
		return inv, nil, nil
	}
	return inv, plan.why(), nil
}

// IssueByHand issues a draft as the shop does by hand: one made from a
// paid order also records the order's payment, in the same transaction,
// and only then keeps the paid payment text. When that payment cannot be
// recorded the invoice is issued all the same; its sheet says why
// (OrderPayment).
func (s *Service) IssueByHand(ctx context.Context, id string) (*invoices.Invoice, error) {
	inv, _, err := s.IssueSettled(ctx, id)
	return inv, err
}
