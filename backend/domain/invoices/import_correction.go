package invoices

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// The correction of an invoice brought in by the bookkeeping import whose
// lines were worked out from a unit price rounded to the cent instead of
// the amounts the bookkeeping charged (#301): its lines take those
// amounts, in place. Its number, dates, file, payments and links stay; it
// is a correction of the shop's copy, so no credit note is made and
// nothing is sent.

var (
	// ErrImportNotCorrectable: only an issued invoice recorded from
	// elsewhere (as every imported sale is) is corrected so.
	ErrImportNotCorrectable = errs.New("INVOICE_IMPORT_NOT_CORRECTABLE",
		"only an issued invoice recorded from elsewhere can take the amounts its bookkeeping charged")
	// ErrImportLinesChanged: the invoice has other lines than the
	// bookkeeping's record (changed here), so they cannot be matched.
	ErrImportLinesChanged = errs.New("INVOICE_IMPORT_LINES_CHANGED",
		"the invoice's lines are not those of its bookkeeping record: check it by hand")
	// ErrImportPeriodFiled: booked in a closed year or filed VAT period,
	// the invoice is not changed; the shop decides what to do.
	ErrImportPeriodFiled = errs.New("INVOICE_IMPORT_PERIOD_FILED",
		"the invoice is booked in a closed year or filed VAT period and is not changed")
)

// LineCharge is a line's net and VAT, in minor units, as charged where
// the invoice was made.
type LineCharge struct{ Net, VAT int64 }

// ChargedAs is the invoice with its lines, one for one, charged as
// charges says (Line.SetCopied: the amounts are the line's, the unit
// price shows them per unit with its decimals). The invoice itself is
// not changed.
func (i Invoice) ChargedAs(charges []LineCharge) (Invoice, error) {
	if !i.External || i.Status != Issued {
		return Invoice{}, ErrImportNotCorrectable
	}
	if len(charges) != len(i.Lines) {
		return Invoice{}, ErrImportLinesChanged
	}
	out := i
	out.Lines = make([]Line, len(i.Lines))
	for k, l := range i.Lines {
		l.SetCopied(charges[k].Net, charges[k].VAT, i.PricesIncludeTax)
		out.Lines[k] = l
	}
	return out, nil
}

// TotalsDiffer says two totals are not the same: in net or VAT (and so,
// or not, in total).
func TotalsDiffer(a, b Totals) bool { return a.Net != b.Net || a.VAT != b.VAT }

// MayBeOffByRounding says an imported invoice may be off by the rounding
// of #301 although it cannot be compared with its bookkeeping record (not
// connected, not found): a line that does not carry the amounts it was
// charged (it came in before the fix) for another quantity than one, or a
// balance left open or paid too much. It only lists the invoice, for the
// shop to check against its PDF; it never proves a total, nor does the
// payment.
func (i Invoice) MayBeOffByRounding(today time.Time) bool {
	old := false
	for _, l := range i.Lines {
		if l.Copied() {
			continue
		}
		old = true
		if l.QuantityMilli != 1000 && l.QuantityMilli != -1000 {
			return true
		}
	}
	return old && i.Settlement(today).Balance != 0
}
