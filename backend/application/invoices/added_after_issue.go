package invoices

import (
	"context"
	"errors"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// An order line added after the order's invoice was issued (#337): packing
// finished after the carrier scan, an item added for one refunded. The
// issued invoice never changes. The added items go, as positive lines with
// their own VAT, on the draft credit note made for the order's refunds when
// it stays a credit with them (invoices.Invoice.TakesAddedLines) -- the
// credit note then comes to what was paid back. Otherwise the shop is told
// to invoice them (events.InvoiceLinesNotInvoiced).
//
// Both the line (OrderLineAdded) and the refund (RefundChanged) settle the
// lines waiting, under the invoice's lock, so the result is the same
// whichever comes first; a line is recorded once (invoices.AddedLineRepository),
// so a replay adds nothing.

// Why added lines are to be invoiced by the shop.
const (
	notInvoicedNoCreditNote = "no_credit_note"
	notInvoicedEdited       = "credit_note_edited"
	notInvoicedExceeds      = "exceeds_credit"
	notInvoicedDeleted      = "credit_note_deleted"
)

// WithAddedLines puts the items added to an order after its invoice was
// issued on a credit note, or tells the shop to invoice them. Without it
// they are left alone.
func (s *Service) WithAddedLines(r invoices.AddedLineRepository) *Service {
	s.added = r
	return s
}

// lineAddedAfterIssue is OrderLineAdded for an order whose invoice inv
// (locked) is issued: the line is recorded and the waiting lines settled.
// A line with nothing to pay (a free item) is left alone.
func (s *Service) lineAddedAfterIssue(ctx context.Context, inv *invoices.Invoice, salesOrderID, lineItemID string) error {
	if s.added == nil || !addedLinesInvoice(inv) {
		return nil
	}
	items, err := s.orders.ListAllBySalesOrder(ctx, salesOrderID)
	if err != nil {
		return err
	}
	li, ok := lineByID(items, lineItemID)
	if !ok || li.TotalExclTax()+li.TotalTaxMinorUnits == 0 {
		return nil
	}
	if _, err := s.added.Add(ctx, invoices.AddedLine{LineItemID: lineItemID, SalesOrderID: salesOrderID, InvoiceID: inv.ID}); err != nil {
		return err
	}
	return s.settleAddedLines(ctx, inv)
}

// addedLinesInvoice: an issued invoice made here for an order.
func addedLinesInvoice(inv *invoices.Invoice) bool {
	return inv.Status == invoices.Issued && !inv.IsCreditNote() && !inv.External && inv.SalesOrderID != nil
}

// settleAddedLines puts inv's waiting added lines on the draft credit note
// of the order's refunds, or tells the shop to invoice them. While a refund
// of the order is still to get its credit note by itself, they wait for it
// (RefundChanged settles them once it has).
func (s *Service) settleAddedLines(ctx context.Context, inv *invoices.Invoice) error {
	if s.added == nil || !addedLinesInvoice(inv) {
		return nil
	}
	waiting, err := s.added.Waiting(ctx, inv.ID)
	if err != nil || len(waiting) == 0 {
		return err
	}
	if wait, err := s.refundToCredit(ctx, *inv.SalesOrderID); err != nil || wait {
		return err
	}
	items, err := s.orders.ListAllBySalesOrder(ctx, *inv.SalesOrderID)
	if err != nil {
		return err
	}
	var added []oms.SalesOrderLineItem
	ids := make([]string, 0, len(waiting))
	for _, w := range waiting {
		ids = append(ids, w.LineItemID)
		if li, ok := lineByID(items, w.LineItemID); ok {
			added = append(added, li)
		}
	}
	note, err := s.refundsCreditNote(ctx, inv)
	if err != nil {
		return err
	}
	if note == nil {
		return s.toInvoice(ctx, inv, ids, added, notInvoicedNoCreditNote)
	}
	inputs := make([]LineInput, len(added))
	for i, li := range added {
		inputs[i] = orderLine(li)
	}
	lines, err := s.lines(ctx, inputs, note.PricesIncludeTax)
	if err != nil {
		return err
	}
	switch {
	case note.LinesEdited:
		return s.toInvoice(ctx, inv, ids, added, notInvoicedEdited)
	case !note.TakesAddedLines(lines):
		return s.toInvoice(ctx, inv, ids, added, notInvoicedExceeds)
	}
	beforeLines, beforeGross := len(note.Lines), note.Totals().Gross
	note.Lines = append(note.Lines, lines...)
	note.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, note); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, s.outbox, events.InvoiceAddedLinesCredited, note.ID,
		eventrecord.Data{"sales_order_id": *inv.SalesOrderID, "invoice_id": inv.ID, "line_item_ids": ids},
		eventrecord.NewChanges().Set("line_count", beforeLines, len(note.Lines)).Set("gross_minor_units", beforeGross, note.Totals().Gross)); err != nil {
		return err
	}
	return s.added.Settle(ctx, ids, invoices.AddedLineCredited, &note.ID)
}

// refundToCredit: a refund of the order is still to get its credit note
// by itself (RefundChanged has not handled it yet).
func (s *Service) refundToCredit(ctx context.Context, salesOrderID string) (bool, error) {
	if s.refunds == nil || s.credits == nil {
		return false, nil
	}
	all, err := s.refunds.ListBySalesOrder(ctx, salesOrderID)
	if err != nil {
		return false, err
	}
	for _, r := range all {
		if r.CreditsItself() {
			return true, nil
		}
	}
	return false, nil
}

// refundsCreditNote is the draft credit note of inv made for its refunds,
// locked; nil when there is none.
func (s *Service) refundsCreditNote(ctx context.Context, inv *invoices.Invoice) (*invoices.Invoice, error) {
	if s.credits == nil {
		return nil, nil
	}
	note, created, err := s.openCreditNote(ctx, inv)
	if err != nil || created {
		return nil, err
	}
	return note, nil
}

// toInvoice marks the lines as to be invoiced by the shop and tells it.
func (s *Service) toInvoice(ctx context.Context, inv *invoices.Invoice, ids []string, added []oms.SalesOrderLineItem, reason string) error {
	if err := s.added.Settle(ctx, ids, invoices.AddedLineToInvoice, nil); err != nil {
		return err
	}
	return s.recordNotInvoiced(ctx, inv, ids, added, reason)
}

func (s *Service) recordNotInvoiced(ctx context.Context, inv *invoices.Invoice, ids []string, added []oms.SalesOrderLineItem, reason string) error {
	names := make([]string, len(added))
	var gross int64
	for i, li := range added {
		names[i] = li.Name
		gross += li.TotalExclTax() + li.TotalTaxMinorUnits
	}
	data := eventrecord.Data{"sales_order_id": *inv.SalesOrderID, "line_item_ids": ids, "items": names,
		"gross_minor_units": gross, "currency": inv.Currency, "reason": reason, "order_number": ""}
	if order, err := s.orders.FindByID(ctx, *inv.SalesOrderID); err == nil {
		data["order_number"] = order.Number
	} else if !errors.Is(err, oms.ErrSalesOrderNotFound) {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.InvoiceLinesNotInvoiced, inv.ID, data)
}

// releaseAddedLines takes the added lines off a credit note about to be
// deleted: the shop is to invoice them.
func (s *Service) releaseAddedLines(ctx context.Context, note invoices.Invoice) error {
	if s.added == nil || !note.IsCreditNote() {
		return nil
	}
	released, err := s.added.Release(ctx, note.ID)
	if err != nil || len(released) == 0 {
		return err
	}
	inv, err := s.repo.Get(ctx, *note.CreditsInvoiceID)
	if err != nil || inv.SalesOrderID == nil {
		return err
	}
	items, err := s.orders.ListAllBySalesOrder(ctx, *inv.SalesOrderID)
	if err != nil {
		return err
	}
	ids := make([]string, len(released))
	var added []oms.SalesOrderLineItem
	for i, r := range released {
		ids[i] = r.LineItemID
		if li, ok := lineByID(items, r.LineItemID); ok {
			added = append(added, li)
		}
	}
	return s.recordNotInvoiced(ctx, inv, ids, added, notInvoicedDeleted)
}

func lineByID(items []oms.SalesOrderLineItem, id string) (oms.SalesOrderLineItem, bool) {
	for _, li := range items {
		if li.ID == id {
			return li, true
		}
	}
	return oms.SalesOrderLineItem{}, false
}
