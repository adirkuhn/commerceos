package invoices

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An order's refunds on its invoice (#295, part 1). The invoice is made
// net of what was refunded before it (orderLines); a draft follows a
// refund recorded later (followRefund). A refund paid back is a negative
// payment on the invoice it is recorded on, one per refund, linked to it
// (recordRefundPayments). A refund recorded once the invoice was issued
// is the credit note's (refund_credit_notes.go).

// SourceOrderRefund is the payment source of a refund paid back: the
// ref's id is the refund's, so it is recorded once, and a bank or payout
// import's payment of it is linked instead (application/paydedupe).
const SourceOrderRefund = "order_refund"

// WithOrderRefunds links an order's refunds to its invoice and records
// those paid back as negative payments. Without it refunds are left out
// of the invoice's lines all the same, but linked to nothing.
func (s *Service) WithOrderRefunds(r oms.SalesOrderRefundLinks) *Service {
	s.refunds = r
	return s
}

// RefundChanged brings the order's invoice up to date with one of its
// refunds, recorded or paid back (oms.sales_order_refund.created and
// .paid): a draft takes it off its lines, or is marked for review when
// its lines were edited by hand; an issued invoice it is recorded on
// gets the negative payment of each refund paid back. Run again it
// changes nothing. A refund or order without an invoice is left alone.
func (s *Service) RefundChanged(ctx context.Context, refundID string) error {
	if s.refunds == nil {
		return nil
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		refund, err := s.refunds.FindByID(ctx, refundID)
		if errors.Is(err, oms.ErrSalesOrderRefundNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found, err := s.repo.FindBySalesOrder(ctx, refund.SalesOrderID)
		if errors.Is(err, invoices.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		inv, err := s.lockForOrderPayment(ctx, *found)
		if err != nil {
			return err
		}
		if inv.Status == invoices.Draft {
			return s.followRefund(ctx, inv, *refund)
		}
		// Recorded after the invoice was issued: a credit note's
		// (refund_credit_notes.go). Its payment goes on the invoice.
		if err := s.creditAfterIssue(ctx, inv, *refund); err != nil {
			return err
		}
		// Items added for the refund go on its credit note (#337).
		if err := s.settleAddedLines(ctx, inv); err != nil {
			return err
		}
		return s.recordRefundPayments(ctx, inv.ID, refund.ID)
	})
	if err != nil {
		return fmt.Errorf("invoiceRefundChanged: %w", err)
	}
	return nil
}

// followRefund takes a refund recorded after its order's draft was made
// off the draft's lines: they are made from the order again, net of its
// refunds, and the refunds are linked to it. A draft the shop edited (or
// reopened) keeps its lines and is marked for review instead. A draft of
// an order whose goods were all refunded is deleted: there is nothing to
// invoice. A refund linked already is in the draft.
func (s *Service) followRefund(ctx context.Context, inv *invoices.Invoice, refund oms.SalesOrderRefund) error {
	if refund.InvoiceID != nil {
		return nil
	}
	data := eventrecord.Data{"sales_order_id": refund.SalesOrderID, "refund_id": refund.ID}
	if !inv.RefreshableFromOrder() {
		if inv.RefundReview {
			return nil
		}
		inv.RefundReview, inv.UpdatedAt = true, s.now().UTC()
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceRefundReviewFlagged, inv.ID, data,
			eventrecord.NewChanges().Set("refund_review", false, true))
	}
	return s.refreshDraftFromOrder(ctx, inv, refund.SalesOrderID, events.InvoiceRefundApplied, data)
}

// refreshDraftFromOrder makes a refreshable draft's lines from its order
// again -- every line, net of its refunds -- and links the refunds to it,
// recording applied; a draft of an order whose goods were all refunded is
// deleted. Each run reads the whole order, so the last of several changes
// leaves the draft complete whatever order they come in.
func (s *Service) refreshDraftFromOrder(ctx context.Context, inv *invoices.Invoice, salesOrderID string, applied events.ActionType, data eventrecord.Data) error {
	items, err := s.orders.ListAllBySalesOrder(ctx, salesOrderID)
	if err != nil {
		return err
	}
	if oms.EveryGoodsLineRefunded(items) {
		if err := s.repo.Delete(ctx, inv.ID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceDeleted, inv.ID, eventrecord.Data{"reason": "order_refunded", "sales_order_id": salesOrderID})
	}
	before := *inv
	in, labelled := orderLines(items)
	lines, err := s.lines(ctx, in, inv.PricesIncludeTax)
	if err != nil {
		return err
	}
	inv.Lines, inv.UpdatedAt = lines, s.now().UTC()
	labelLines(inv, labelled)
	if err := s.repo.Update(ctx, inv); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, s.outbox, applied, inv.ID, data, eventrecord.NewChanges().
		Set("line_count", len(before.Lines), len(inv.Lines)).
		Set("gross_minor_units", before.Totals().Gross, inv.Totals().Gross)); err != nil {
		return err
	}
	return s.linkOrderRefunds(ctx, salesOrderID, inv.ID)
}

// linkOrderRefunds links the order's refunds no invoice records yet to
// invoiceID, made net of them, with an event each.
func (s *Service) linkOrderRefunds(ctx context.Context, salesOrderID, invoiceID string) error {
	if s.refunds == nil {
		return nil
	}
	ids, err := s.refunds.LinkInvoice(ctx, salesOrderID, invoiceID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundLinked, id, eventrecord.Data{"sales_order_id": salesOrderID},
			eventrecord.NewChanges().Set("invoice_id", nil, invoiceID)); err != nil {
			return err
		}
	}
	return nil
}

// recordRefundPayments records, on an issued invoice, the negative
// payment of each refund recorded on it that was paid back and has none
// (only that refund when only is not ""): the payment a bank or payout
// import recorded of it already when there is one (same amount, dated
// close to it, not another refund's), else a new one. Each refund links
// its own, also when amounts are equal. A refund whose payment the shop
// removed is left without one until it is paid back again.
func (s *Service) recordRefundPayments(ctx context.Context, invoiceID, only string) error {
	if s.refunds == nil {
		return nil
	}
	inv, err := s.repo.Get(ctx, invoiceID)
	if err != nil {
		return err
	}
	if inv.Status != invoices.Issued || inv.IsCreditNote() || inv.External || inv.SalesOrderID == nil {
		return nil
	}
	refunds, err := s.refunds.ListBySalesOrder(ctx, *inv.SalesOrderID)
	if err != nil {
		return err
	}
	var order *oms.SalesOrder
	for _, r := range refunds {
		if (only != "" && r.ID != only) || r.IsOpen() || r.PaidOn == nil || r.InvoicePaymentID != nil || r.InvoiceID == nil || *r.InvoiceID != inv.ID || r.AmountMinorUnits <= 0 {
			continue
		}
		if order == nil {
			if order, err = s.orders.FindByID(ctx, *inv.SalesOrderID); err != nil {
				return err
			}
		}
		in, err := s.refundPayment(ctx, *order, *inv, r)
		if err != nil {
			return err
		}
		_, paymentID, err := s.recordPaymentID(ctx, inv.ID, in)
		if err != nil {
			return err
		}
		linked, err := s.refunds.LinkPayment(ctx, r.ID, paymentID)
		if err != nil {
			return err
		}
		if !linked {
			return fmt.Errorf("refund %s: payment %s not linked", r.ID, paymentID)
		}
		if err := eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundLinked, r.ID, eventrecord.Data{"sales_order_id": r.SalesOrderID},
			eventrecord.NewChanges().Set("invoice_payment_id", nil, paymentID)); err != nil {
			return err
		}
	}
	return nil
}

// refundPayment is the negative payment that records refund r paid back
// on inv: on the day it was paid back (the invoice's issue date when that
// day is in a closed year or filed VAT period), on the account the
// order's payment method books on, as the order's payment is.
func (s *Service) refundPayment(ctx context.Context, order oms.SalesOrder, inv invoices.Invoice, r oms.SalesOrderRefund) (PaymentInput, error) {
	paidOn, err := s.unlockedDay(ctx, *r.PaidOn, inv)
	if err != nil {
		return PaymentInput{}, err
	}
	in := PaymentInput{PaidOn: paidOn, AmountMinor: -r.AmountMinorUnits, Note: refundNote(r, order.Number),
		Source: &dedupe.Ref{Source: SourceOrderRefund, ExternalID: r.ID}}
	if s.orderPayments == nil {
		return in, nil
	}
	plan, err := s.orderPayment(ctx, inv)
	if err != nil {
		return PaymentInput{}, err
	}
	if plan.State == OrderPaymentNone {
		return in, nil
	}
	booking, err := s.orderPayments.Bookings.BookingFor(ctx, plan.Channel, plan.Method)
	switch {
	case errors.Is(err, paymentmethods.ErrNoAccount):
		// Waits for its bank transaction, as any payment without one.
	case err != nil:
		return PaymentInput{}, err
	case !booking.NotPaidAtCheckout:
		in.LedgerAccountID = booking.LedgerAccountID
	}
	return in, nil
}

// unlockedDay is day, or inv's issue date when day is in a closed year
// or filed VAT period (as orderPaidOn).
func (s *Service) unlockedDay(ctx context.Context, day time.Time, inv invoices.Invoice) (time.Time, error) {
	if s.orderPayments == nil || s.orderPayments.Locks == nil || inv.IssueDate == nil {
		return day, nil
	}
	lock, err := s.orderPayments.Locks.Lock(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if lock.Check(day, false) != nil {
		return *inv.IssueDate, nil
	}
	return day, nil
}

// refundNote says what the payment pays back: "Refund 2 × Product B,
// order CO-1042".
func refundNote(r oms.SalesOrderRefund, orderNumber string) string {
	item := r.ItemName
	if r.Quantity > 1 {
		item = fmt.Sprintf("%d × %s", r.Quantity, item)
	}
	return "Refund " + item + ", order " + orderNumber
}

// unlinkRefund takes a payment about to be removed off the refund it
// records, with an event: the refund stays paid, open for a payment
// again.
func (s *Service) unlinkRefund(ctx context.Context, inv invoices.Invoice, paymentID string) error {
	if s.refunds == nil {
		return nil
	}
	refundID, err := s.refunds.UnlinkPayment(ctx, paymentID)
	if err != nil || refundID == "" {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundUnlinked, refundID,
		eventrecord.Data{"sales_order_id": deref(inv.SalesOrderID), "invoice_id": inv.ID},
		eventrecord.NewChanges().Set("invoice_payment_id", paymentID, nil))
}

// receivedAny says the invoice has a payment received, not paid back: a
// refund's negative payment alone is not the order's payment.
func receivedAny(payments []invoices.Payment) bool {
	for _, p := range payments {
		if p.AmountMinor > 0 {
			return true
		}
	}
	return false
}
