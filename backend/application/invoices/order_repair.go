package invoices

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The repair of invoices made from a sales order before issue #116, whose
// total is not the order's or a line's VAT code not the order line's
// (invoices.PlanRepair): a dry run lists them and what it would do;
// applying it does that, one invoice per transaction. Run again it finds
// nothing left to do: a corrected invoice agrees with its order, a
// reissued one is credited and no longer the order's.

// RepairStore is what the repair reads and changes besides the invoices
// (infrastructure/repositories.InvoiceRepo).
type RepairStore interface {
	// OrderInvoices pages through the issued invoices made here from an
	// order (not external, credit notes or imported), in id order after
	// after, at most limit.
	OrderInvoices(ctx context.Context, after string, limit int) ([]invoices.OrderInvoice, error)
	UnlinkOrder(ctx context.Context, invoiceID string) error
	MovePayments(ctx context.Context, fromID, toID string) (int, error)
}

// OrderRepair is what the repair needs.
type OrderRepair struct {
	Store    RepairStore
	Bookings invoices.Bookings
	Locks    Locks
}

// WithOrderRepair lets the shop repair invoices that do not come to their
// order's total.
func (s *Service) WithOrderRepair(r OrderRepair) *Service {
	s.repair = &r
	return s
}

// ErrRepairOff means the service was built without what the repair needs.
var ErrRepairOff = errors.New("invoices: the order total repair is not set up in this service")

// repairPage is how many invoices are read at a time.
const repairPage = 500

// RepairCase is an invoice whose total (or a line's VAT code) is not its
// order's: what it is and what the repair does (or did) to it.
type RepairCase struct {
	// Reason is why it is up for repair: its total, or a VAT code with
	// the right total.
	Reason        invoices.RepairReason
	InvoiceID     string
	InvoiceNumber string
	SalesOrderID  string
	OrderNumber   string
	Currency      string
	// OrderTotal is what the order's invoice is to come to: the order's
	// total, net of what was refunded before it (invoices.OrderBasis).
	OrderTotal   int64
	InvoiceTotal int64
	// Paid is what was received for it, less what was paid back.
	Paid int64
	// Sent: emailed or marked as sent. Filed: booked in a closed year or
	// filed VAT period.
	Sent, Filed bool
	Action      invoices.RepairAction
	Skip        invoices.RepairSkip
	// Applied, with what was made (a reissue) and what the order's
	// invoice comes to now (TotalAfter), once the repair ran; Error says
	// why it did not.
	Applied          bool
	TotalAfter       int64
	CreditNoteID     string
	CreditNoteNumber string
	NewInvoiceID     string
	NewInvoiceNumber string
	Error            string
}

// Difference is the invoice's total less the order's.
func (c RepairCase) Difference() int64 { return c.InvoiceTotal - c.OrderTotal }

// RepairReport is what a run found (Checked invoices made from an order)
// and, applied, did.
type RepairReport struct {
	Checked int
	Cases   []RepairCase
}

// OrderTotalRepair is the dry run: every invoice made here from an order
// whose total is not the order's, or whose line is under another VAT code
// than its order line, and what the repair would do. Nothing changes.
func (s *Service) OrderTotalRepair(ctx context.Context) (*RepairReport, error) {
	if s.repair == nil {
		return nil, ErrRepairOff
	}
	var out RepairReport
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		lock, err := s.repair.Locks.Lock(ctx)
		if err != nil {
			return err
		}
		after := ""
		for {
			page, err := s.repair.Store.OrderInvoices(ctx, after, repairPage)
			if err != nil {
				return err
			}
			for _, oi := range page {
				out.Checked++
				if invoices.RepairReasonOf(oi.Invoice, oi.OrderTotalMinor, oi.Lines()) == "" {
					continue
				}
				c, err := s.repairCase(ctx, oi, lock)
				if err != nil {
					return err
				}
				out.Cases = append(out.Cases, c)
			}
			if len(page) < repairPage {
				return nil
			}
			after = page[len(page)-1].Invoice.ID
		}
	})
	if err != nil {
		return nil, fmt.Errorf("orderTotalRepair: %w", err)
	}
	return &out, nil
}

// RepairOrderTotals applies the repair to the invoices of the dry run
// named in ids (all of them when none), each in its own transaction: one
// that cannot be repaired says why and the others go on. Each is looked
// at again first, so a run repeated changes nothing more.
func (s *Service) RepairOrderTotals(ctx context.Context, ids []string) (*RepairReport, error) {
	found, err := s.OrderTotalRepair(ctx)
	if err != nil {
		return nil, err
	}
	only := map[string]bool{}
	for _, id := range ids {
		only[id] = true
	}
	out := RepairReport{Checked: found.Checked}
	for _, c := range found.Cases {
		if len(only) > 0 && !only[c.InvoiceID] {
			continue
		}
		if c.Action != invoices.RepairNone {
			done, err := s.repairOne(ctx, c.InvoiceID)
			if err != nil {
				c.Error = err.Error()
			} else {
				c = done
			}
		}
		out.Cases = append(out.Cases, c)
	}
	return &out, nil
}

// repairCase reads what deciding needs besides the order's lines (where
// the invoice and its payments are booked) and plans the repair.
func (s *Service) repairCase(ctx context.Context, oi invoices.OrderInvoice, lock periods.Lock) (RepairCase, error) {
	inv := oi.Invoice
	// What it is to come to: the order net of its refunds (#295).
	// Those recorded after it was issued are a credit note's (oi.Lines).
	lines := oi.Lines()
	owed, _ := invoices.OrderBasis(inv, oi.OrderTotalMinor, lines)
	c := RepairCase{InvoiceID: inv.ID, InvoiceNumber: inv.Number, SalesOrderID: deref(inv.SalesOrderID), OrderNumber: oi.OrderNumber,
		Currency: inv.Currency, OrderTotal: owed, InvoiceTotal: inv.Totals().Gross, Paid: inv.Settlement(s.now()).Paid,
		Sent: inv.SentAt != nil, Reason: invoices.RepairReasonOf(inv, oi.OrderTotalMinor, lines)}
	booked, err := s.repair.Bookings.BookedOn(ctx, []string{source(posting.SalesInvoice, inv.ID)})
	if err != nil {
		return c, err
	}
	filed := periods.Lock{YearsTo: lock.YearsTo, VATTo: lock.VATTo}
	c.Filed = inv.IssueDate != nil && filed.Locked(*inv.IssueDate)
	for _, d := range booked {
		c.Filed = c.Filed || filed.Locked(d)
	}
	paymentLocked := false
	if len(inv.Payments) > 0 {
		var sources []string
		for _, p := range inv.Payments {
			paymentLocked = paymentLocked || lock.Locked(p.PaidOn)
			sources = append(sources, source(posting.InvoicePayment, p.ID))
		}
		dates, err := s.repair.Bookings.BookedOn(ctx, sources)
		if err != nil {
			return c, err
		}
		for _, d := range dates {
			paymentLocked = paymentLocked || lock.Locked(d)
		}
	}
	c.Action, c.Skip = invoices.PlanRepair(inv, oi.OrderCurrency, oi.OrderTotalMinor, lines, c.Filed, paymentLocked)
	return c, nil
}

// repairOne looks at one invoice again and repairs it as planned.
func (s *Service) repairOne(ctx context.Context, invoiceID string) (RepairCase, error) {
	var out RepairCase
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, invoiceID)
		if err != nil {
			return err
		}
		if inv.SalesOrderID == nil || inv.Status != invoices.Issued || inv.External || inv.IsCreditNote() {
			return invoices.ErrNotFound
		}
		order, err := s.orders.FindByID(ctx, *inv.SalesOrderID)
		if err != nil {
			return err
		}
		lock, err := s.repair.Locks.Lock(ctx)
		if err != nil {
			return err
		}
		items, err := s.orders.ListAllBySalesOrder(ctx, *inv.SalesOrderID)
		if err != nil {
			return err
		}
		after, err := s.refundsAfterIssue(ctx, *inv.SalesOrderID)
		if err != nil {
			return err
		}
		oi := invoices.OrderInvoice{Invoice: *inv, OrderNumber: order.Number, OrderCurrency: order.CurrencyCode, OrderTotalMinor: order.TotalMinorUnits,
			OrderLines: items, RefundsAfterIssue: after}
		c, err := s.repairCase(ctx, oi, lock)
		if err != nil {
			return err
		}
		// The lines it was made from: the order's net of its refunds
		// recorded before it was issued.
		_, items = invoices.OrderBasis(*inv, order.TotalMinorUnits, oi.Lines())
		switch c.Action {
		case invoices.RepairInPlace:
			err = s.correctInPlace(ctx, inv, items, c.Reason)
		case invoices.RepairReissue:
			err = s.reissue(ctx, inv, items, &c)
		}
		if err != nil {
			return err
		}
		c.Applied = c.Action != invoices.RepairNone
		c.TotalAfter = inv.Totals().Gross
		out = c
		return nil
	})
	if err != nil {
		return RepairCase{}, fmt.Errorf("repairOrderTotal: %w", err)
	}
	return out, nil
}

// copiedLines are the order's lines copied as charged onto lines made
// from them before (invoices.MadeFromOrderLines): their wording stays
// (unless it is the old "5 × name"), and a line the order left without a
// VAT code keeps the one it had.
func (s *Service) copiedLines(ctx context.Context, old []invoices.Line, items []oms.SalesOrderLineItem, pricesIncludeTax bool) ([]invoices.Line, error) {
	in := make([]LineInput, len(items))
	for i, li := range items {
		l := orderLine(li)
		l.Description = invoices.UnfoldedDescription(old[i].Description, l.Description, li.Quantity)
		if l.VATCodeID == nil {
			l.VATCodeID = old[i].VATCodeID
		}
		l.ProductID = old[i].ProductID
		in[i] = l
	}
	return s.lines(ctx, in, pricesIncludeTax)
}

// correctInPlace gives an invoice never sent, in an open period, the
// order's amounts as charged. Its number, dates and wording stay; its
// entry is posted again (the journal reverses the old one).
func (s *Service) correctInPlace(ctx context.Context, inv *invoices.Invoice, items []oms.SalesOrderLineItem, reason invoices.RepairReason) error {
	before := inv.Totals()
	codesBefore := lineCodes(inv.Lines)
	lines, err := s.copiedLines(ctx, inv.Lines, items, inv.PricesIncludeTax)
	if err != nil {
		return err
	}
	for i := range lines {
		lines[i].ID = inv.Lines[i].ID
	}
	inv.Lines = lines
	inv.UpdatedAt = s.now().UTC()
	if s.texts != nil {
		// The payment text names what is left to pay.
		text, err := s.texts.PaymentText(ctx, *inv, inv.Settlement(s.now()).Balance <= 0)
		if err != nil {
			return err
		}
		if err := inv.FixPaymentText(text); err != nil {
			return err
		}
	}
	if err := s.repo.Update(ctx, inv); err != nil {
		return err
	}
	after := inv.Totals()
	return eventrecord.Record(ctx, s.outbox, events.InvoiceCorrected, inv.ID, eventrecord.Data{
		"sales_order_id": deref(inv.SalesOrderID), "reason": string(reason), "gross_before_minor_units": before.Gross, "gross_minor_units": after.Gross,
		"vat_before_minor_units": before.VAT, "vat_minor_units": after.VAT,
		"vat_codes_before": codesBefore, "vat_codes": lineCodes(inv.Lines),
	})
}

// lineCodes are the lines' VAT codes in order ("" for a line without).
func lineCodes(lines []invoices.Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = deref(l.VATCodeID)
	}
	return out
}

// reissue cancels a sent (or filed) invoice with a credit note in full
// and replaces it with a new one copied from the order, which becomes
// the order's invoice and takes its payments. Both are issued today.
func (s *Service) reissue(ctx context.Context, inv *invoices.Invoice, items []oms.SalesOrderLineItem, c *RepairCase) error {
	today, err := s.shopNow(ctx)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	note, err := inv.CreditNote()
	if err != nil {
		return err
	}
	note.TenantID, note.CreatedAt, note.UpdatedAt = tenant.IDFromContext(ctx), now, now
	if err := s.repo.Create(ctx, &note); err != nil {
		return err
	}
	if err := s.recordCreated(ctx, note); err != nil {
		return err
	}
	if err := s.issueNow(ctx, &note, inv.WorkflowID, today, false); err != nil {
		return err
	}

	if err := s.repair.Store.UnlinkOrder(ctx, inv.ID); err != nil {
		return err
	}
	lines, err := s.copiedLines(ctx, inv.Lines, items, inv.PricesIncludeTax)
	if err != nil {
		return err
	}
	next := invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, CustomerID: inv.CustomerID, SalesOrderID: inv.SalesOrderID,
		BillTo: inv.BillTo, Reference: inv.Reference, Currency: inv.Currency, PricesIncludeTax: inv.PricesIncludeTax, Language: inv.Language,
		PaymentTermDays: inv.PaymentTermDays, Notes: inv.Notes, LayoutID: inv.LayoutID, WorkflowID: inv.WorkflowID,
		SenderIdentityID: inv.SenderIdentityID, Lines: lines, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.Create(ctx, &next); err != nil {
		return err
	}
	if err := s.recordCreated(ctx, next); err != nil {
		return err
	}
	paid := inv.Settlement(today).Paid >= next.Totals().Gross
	if err := s.issueNow(ctx, &next, next.WorkflowID, today, paid); err != nil {
		return err
	}
	moved, err := s.repair.Store.MovePayments(ctx, inv.ID, next.ID)
	if err != nil {
		return err
	}
	repost := []string{}
	for _, p := range inv.Payments {
		repost = append(repost, source(posting.InvoicePayment, p.ID))
		if p.BankTransactionID != nil {
			repost = append(repost, source(posting.BankTransaction, *p.BankTransactionID))
		}
	}
	c.CreditNoteID, c.CreditNoteNumber, c.NewInvoiceID, c.NewInvoiceNumber = note.ID, note.Number, next.ID, next.Number
	*inv = next // what the order is invoiced by now
	return eventrecord.Record(ctx, s.outbox, events.InvoiceReissued, c.InvoiceID, eventrecord.Data{
		"sales_order_id": deref(next.SalesOrderID), "reason": string(c.Reason), "credit_note_id": note.ID, "invoice_id": next.ID, "payments": moved, "repost": repost,
	})
}

// issueNow issues a draft made in this transaction in series and saves
// it, as Issue does.
func (s *Service) issueNow(ctx context.Context, inv *invoices.Invoice, series *string, today time.Time, paid bool) error {
	if err := s.issue(ctx, inv, series, today, paid); err != nil {
		return err
	}
	if err := s.repo.Update(ctx, inv); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.InvoiceIssued, inv.ID,
		eventrecord.Data{"number": inv.Number, "gross_minor_units": inv.Totals().Gross, "currency": inv.Currency})
}
