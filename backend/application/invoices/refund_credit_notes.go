package invoices

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A refund recorded after its order's invoice was issued (#295, PR 3): the
// issued invoice never changes. A draft credit note credits only the
// refunded units, for the shop to check and issue; the money paid back
// stays a negative payment on the invoice (recordRefundPayments,
// ErrPaymentOnCreditNote), the credit note only links the refund.
//
//   - One credit note per invoice while it is a draft: a later refund of
//     the same invoice adds its lines to the draft credit note made for an
//     earlier one, so the shop checks and issues one document. Once that
//     note is issued, the next refund gets a draft of its own.
//   - Made by itself (RefundChanged) only for a refund recorded from a
//     pick or pack change (oms.SalesOrderRefund.CreditsItself) on an
//     invoice made here whose lines the shop never typed by hand. Any
//     other -- read in from before refunds were recorded, on an invoice
//     edited by hand, or one that cannot be credited -- is linked to the
//     invoice as due for a credit note, which the shop makes by hand
//     (MakeRefundCreditNote).
//   - Deleting the draft credit note unlinks its refunds: they stay, due
//     for a credit note again, and are never credited again by themselves.

// WithRefundCredits lets a refund recorded after its invoice was issued
// get a draft credit note. Without it such a refund is linked to nothing.
func (s *Service) WithRefundCredits(c oms.SalesOrderRefundCredits) *Service {
	s.credits = c
	return s
}

// ErrRefundCreditsOff means the service was built without refund credit
// notes (WithOrderRefunds and WithRefundCredits).
var ErrRefundCreditsOff = errors.New("invoices: refund credit notes are not set up in this service")

// MakeRefundCreditNote is the shop's "Make credit note" on a refund of an
// order whose invoice was issued without leaving it out: a draft credit
// note for the refunded units (or the lines added to the invoice's draft
// credit note for an earlier refund), linked to the refund. A refund paid
// back gets its negative payment on the invoice too. Refused for a refund
// credited already (oms.ErrRefundCredited), one the invoice was made
// without (oms.ErrRefundInInvoice), one of an order without an issued
// invoice (oms.ErrRefundNoIssuedInvoice), and one that gives back nothing
// or whose line is gone.
func (s *Service) MakeRefundCreditNote(ctx context.Context, refundID string) (*invoices.Invoice, error) {
	if s.refunds == nil || s.credits == nil {
		return nil, ErrRefundCreditsOff
	}
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		refund, err := s.refunds.FindByID(ctx, refundID)
		if err != nil {
			return err
		}
		if err := refund.CheckCreditable(); err != nil {
			return err
		}
		inv, err := s.refundInvoice(ctx, *refund)
		if err != nil {
			return err
		}
		// The order and its invoice first, then the refund: the order a
		// refund recorded at the same time (RefundChanged) locks them in.
		locked, err := s.credits.LockByID(ctx, refundID)
		if err != nil {
			return err
		}
		if err := locked.CheckCreditable(); err != nil {
			return err
		}
		note, err := s.creditRefund(ctx, inv, *locked, true)
		if err != nil {
			return err
		}
		if err := s.recordRefundPayments(ctx, inv.ID, locked.ID); err != nil {
			return err
		}
		out, err = s.repo.Get(ctx, note.ID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("makeRefundCreditNote: %w", err)
	}
	return out, nil
}

// refundInvoice is the issued invoice the refund is to be credited on,
// locked: the one it names, else its order's.
func (s *Service) refundInvoice(ctx context.Context, r oms.SalesOrderRefund) (*invoices.Invoice, error) {
	var found *invoices.Invoice
	var err error
	if r.InvoiceID != nil {
		found, err = s.repo.Get(ctx, *r.InvoiceID)
	} else {
		found, err = s.repo.FindBySalesOrder(ctx, r.SalesOrderID)
	}
	if errors.Is(err, invoices.ErrNotFound) {
		return nil, oms.ErrRefundNoIssuedInvoice
	}
	if err != nil {
		return nil, err
	}
	inv, err := s.lockForOrderPayment(ctx, *found)
	if err != nil {
		return nil, err
	}
	if inv.Status != invoices.Issued || inv.IsCreditNote() {
		return nil, oms.ErrRefundNoIssuedInvoice
	}
	return inv, nil
}

// creditAfterIssue is RefundChanged for a refund of an order whose invoice
// inv (locked) is issued: a refund linked to nothing yet gets its draft
// credit note when it credits itself (see the top of this file), else it
// is linked as due for one. A refund linked already is left as it is.
func (s *Service) creditAfterIssue(ctx context.Context, inv *invoices.Invoice, refund oms.SalesOrderRefund) error {
	if s.credits == nil || refund.InvoiceID != nil || refund.CreditNoteID != nil || inv.Status != invoices.Issued || inv.IsCreditNote() {
		return nil
	}
	if refund.SourceChangeID == nil || inv.External {
		// Read in from before, or invoiced elsewhere: it may be
		// credited there already. Left as it was; credited by hand.
		return nil
	}
	locked, err := s.credits.LockByID(ctx, refund.ID)
	if err != nil {
		return err
	}
	if !locked.CreditsItself() {
		return nil
	}
	if inv.LinesEdited {
		return s.linkDue(ctx, inv, *locked)
	}
	_, err = s.creditRefund(ctx, inv, *locked, false)
	if uncreditable(err) {
		return s.linkDue(ctx, inv, *locked)
	}
	return err
}

// uncreditable is a refund that no credit note can credit as it is: the
// shop is to see to it.
func uncreditable(err error) bool {
	return errors.Is(err, oms.ErrRefundNothingToCredit) || errors.Is(err, oms.ErrRefundLineGone) ||
		errors.Is(err, invoices.ErrNothingToCredit) || errors.Is(err, invoices.ErrCreditExceedsInvoice) ||
		errors.Is(err, invoices.ErrCreditNotNegative)
}

// linkDue links the refund to inv, issued without it, as due for a credit
// note the shop makes by hand.
func (s *Service) linkDue(ctx context.Context, inv *invoices.Invoice, r oms.SalesOrderRefund) error {
	linked, err := s.credits.LinkCreditNote(ctx, r.ID, inv.ID, nil)
	if err != nil {
		return err
	}
	if !linked {
		return fmt.Errorf("refund %s: not linked to invoice %s", r.ID, inv.ID)
	}
	return eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundLinked, r.ID, eventrecord.Data{"sales_order_id": r.SalesOrderID},
		eventrecord.NewChanges().Set("invoice_id", nil, inv.ID).Set("after_invoice_issued", false, true))
}

// creditRefund puts refund r (locked, creditable) on a draft credit note
// of inv, issued and locked: the draft credit note made for an earlier
// refund of inv when there is one, else a new one. The lines credit the
// refunded part of r's order line, as charged, to the cent. r is linked
// to the note, and to inv as recorded after it was issued.
func (s *Service) creditRefund(ctx context.Context, inv *invoices.Invoice, r oms.SalesOrderRefund, byHand bool) (*invoices.Invoice, error) {
	if err := r.CheckCreditable(); err != nil {
		return nil, err
	}
	li, err := s.refundedLine(ctx, r)
	if err != nil {
		return nil, err
	}
	note, created, err := s.openCreditNote(ctx, inv)
	if err != nil {
		return nil, err
	}
	in := orderLine(li.CreditedPart(r.Quantity, r.Goods()))
	in.QuantityMilli = -in.QuantityMilli
	in.charged = &charged{net: -in.charged.net, vat: -in.charged.vat}
	lines, err := s.lines(ctx, []LineInput{in}, note.PricesIncludeTax)
	if err != nil {
		return nil, err
	}
	if label, ok := chargeLabels[li.Kind]; ok && strings.TrimSpace(li.Name) == "" {
		lines[0].Description = label.in(note.Language)
	}
	beforeLines, beforeGross := len(note.Lines), note.Totals().Gross
	if created {
		beforeLines, beforeGross = 0, 0
	}
	note.Lines = append(note.Lines, lines...)
	if err := invoices.CheckCredit(*inv, *note); err != nil {
		return nil, err
	}
	note.UpdatedAt = s.now().UTC()
	if created {
		note.CreatedAt = note.UpdatedAt
		if err := s.repo.Create(ctx, note); err != nil {
			return nil, err
		}
		if err := s.recordCreated(ctx, *note); err != nil {
			return nil, err
		}
	} else if err := s.repo.Update(ctx, note); err != nil {
		return nil, err
	}
	if err := eventrecord.Record(ctx, s.outbox, events.InvoiceRefundCredited, note.ID, eventrecord.Data{
		"refund_id": r.ID, "sales_order_id": r.SalesOrderID, "invoice_id": inv.ID, "created": created, "by_hand": byHand,
	}, eventrecord.NewChanges().Set("line_count", beforeLines, len(note.Lines)).Set("gross_minor_units", beforeGross, note.Totals().Gross)); err != nil {
		return nil, err
	}
	linked, err := s.credits.LinkCreditNote(ctx, r.ID, inv.ID, &note.ID)
	if err != nil {
		return nil, err
	}
	if !linked {
		return nil, fmt.Errorf("refund %s: not linked to credit note %s", r.ID, note.ID)
	}
	changes := eventrecord.NewChanges().Set("credit_note_id", nil, note.ID)
	if r.InvoiceID == nil {
		changes = changes.Set("invoice_id", nil, inv.ID)
	}
	if !r.AfterInvoiceIssued {
		changes = changes.Set("after_invoice_issued", false, true)
	}
	if err := eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundLinked, r.ID, eventrecord.Data{"sales_order_id": r.SalesOrderID}, changes); err != nil {
		return nil, err
	}
	return note, nil
}

// refundedLine is the order line refund r refunded part of.
func (s *Service) refundedLine(ctx context.Context, r oms.SalesOrderRefund) (oms.SalesOrderLineItem, error) {
	items, err := s.orders.ListAllBySalesOrder(ctx, r.SalesOrderID)
	if err != nil {
		return oms.SalesOrderLineItem{}, err
	}
	for _, li := range items {
		if li.ID == *r.LineItemID {
			return li, nil
		}
	}
	return oms.SalesOrderLineItem{}, oms.ErrRefundLineGone
}

// openCreditNote is the draft credit note of inv made for its refunds, to
// add a refund's lines to; else a new one (created), not stored yet, with
// inv's customer and billing details and no lines.
func (s *Service) openCreditNote(ctx context.Context, inv *invoices.Invoice) (*invoices.Invoice, bool, error) {
	id, err := s.credits.DraftCreditNoteOf(ctx, inv.ID)
	if err != nil {
		return nil, false, err
	}
	if id != "" {
		note, err := s.repo.GetForUpdate(ctx, id)
		switch {
		case err == nil && note.Status == invoices.Draft && note.IsCreditNote() && *note.CreditsInvoiceID == inv.ID:
			return note, false, nil
		case err != nil && !errors.Is(err, invoices.ErrNotFound):
			return nil, false, err
		}
	}
	note, err := inv.CreditNote()
	if err != nil {
		return nil, false, err
	}
	note.TenantID, note.Lines = tenant.IDFromContext(ctx), nil
	return &note, true, nil
}

// unlinkCreditNote takes a credit note about to be deleted (or merged
// into one of another invoice) off the refunds it credits, with an event
// each: the refunds stay, due for a credit note made by hand. Items added
// after the invoice was issued that were on it are to be invoiced (#337).
func (s *Service) unlinkCreditNote(ctx context.Context, note invoices.Invoice) error {
	if err := s.releaseAddedLines(ctx, note); err != nil {
		return err
	}
	if s.credits == nil || !note.IsCreditNote() {
		return nil
	}
	refunds, err := s.credits.UnlinkCreditNote(ctx, note.ID)
	if err != nil {
		return err
	}
	for _, r := range refunds {
		if err := eventrecord.Record(ctx, s.outbox, events.SalesOrderRefundUnlinked, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "invoice_id": *note.CreditsInvoiceID},
			eventrecord.NewChanges().Set("credit_note_id", note.ID, nil)); err != nil {
			return err
		}
	}
	return nil
}

// refundsAfterIssue are the order's refunds recorded after its invoice
// was issued: a credit note's, not in the invoice's lines.
func (s *Service) refundsAfterIssue(ctx context.Context, salesOrderID string) (oms.SalesOrderRefunds, error) {
	if s.refunds == nil {
		return nil, nil
	}
	all, err := s.refunds.ListBySalesOrder(ctx, salesOrderID)
	if err != nil {
		return nil, err
	}
	return all.AfterInvoiceIssued(), nil
}
