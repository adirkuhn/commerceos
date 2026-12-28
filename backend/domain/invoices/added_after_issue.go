package invoices

import "context"

// An order line added after the order's invoice was issued (#337) -- an
// item added while packing an order the carrier had scanned already. The
// issued invoice never changes. The added item is put, as a positive line
// with its own VAT, on the draft credit note made for the order's refunds
// when that note stays a credit with it (the item came off the refund);
// otherwise the shop is told to invoice it.

// TakesAddedLines says whether this draft credit note can take added
// (positive) lines: a draft credit note not typed by hand, still below
// zero with them.
func (i Invoice) TakesAddedLines(added []Line) bool {
	if i.Status != Draft || !i.IsCreditNote() || i.LinesEdited {
		return false
	}
	with := i
	with.Lines = append(append([]Line(nil), i.Lines...), added...)
	return with.Totals().Gross < 0
}

// AddedLineState is where an order line added after the invoice was issued
// went.
type AddedLineState string

const (
	// AddedLineWaiting: recorded, not settled yet -- a refund of the order
	// that credits itself is still to get its credit note.
	AddedLineWaiting AddedLineState = "waiting"
	// AddedLineCredited: on the draft credit note of the order's refunds.
	AddedLineCredited AddedLineState = "credited"
	// AddedLineToInvoice: on no document; the shop was told to invoice it.
	AddedLineToInvoice AddedLineState = "to_invoice"
)

// AddedLine is one order line added after its order's invoice was issued.
type AddedLine struct {
	LineItemID   string
	SalesOrderID string
	InvoiceID    string
	State        AddedLineState
	// CreditNoteID is the credit note it is on when State is credited.
	CreditNoteID *string
}

// AddedLineRepository keeps the order lines added after their invoice was
// issued, one row a line: handling the same line again changes nothing.
type AddedLineRepository interface {
	// Add records the line as waiting; false when it was recorded already.
	Add(ctx context.Context, l AddedLine) (bool, error)
	// Waiting are the invoice's lines not settled yet, oldest first.
	Waiting(ctx context.Context, invoiceID string) ([]AddedLine, error)
	// Settle moves the lines to state (credited on creditNoteID, or to
	// invoice).
	Settle(ctx context.Context, lineItemIDs []string, state AddedLineState, creditNoteID *string) error
	// Release takes the lines off a credit note about to be deleted: they
	// are to be invoiced by hand. Returns them.
	Release(ctx context.Context, creditNoteID string) ([]AddedLine, error)
}
