package invoices

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
)

var (
	ErrMergeSame = errs.New("INVOICE_MERGE_SAME", "an invoice cannot be merged with itself")
	// ErrMergeIssued: an invoice issued in the shop's own series is never
	// deleted (its number is taken, and it was sent as it is); a credit
	// note undoes it.
	ErrMergeIssued = errs.New("INVOICE_MERGE_ISSUED", "the invoice to remove was issued here and is never deleted; keep it and merge the other into it, or, when both were issued here, credit the one issued twice")
	// ErrMergeKeepDraft: an issued invoice (recorded from elsewhere) is
	// not folded into a draft.
	ErrMergeKeepDraft   = errs.New("INVOICE_MERGE_KEEP_DRAFT", "the invoice to remove is issued and the one to keep a draft; keep the issued one")
	ErrMergeKindsDiffer = errs.New("INVOICE_MERGE_KINDS_DIFFER", "an invoice and a credit note cannot be merged")
	ErrMergeCustomers   = errs.New("INVOICE_MERGE_CUSTOMERS_DIFFER", "the invoices bill different customers; merge the customers first if they are one")
	ErrMergeTwoOrders   = errs.New("INVOICE_MERGE_TWO_ORDERS", "the invoices invoice two different orders; they cannot be merged")
	ErrMergeCurrencies  = errs.New("INVOICE_MERGE_CURRENCIES_DIFFER", "the invoice to remove has payments in another currency than the one to keep")
	// ErrMergeOverpaid: payments are never dropped silently; the shop
	// deletes the one recorded twice (or unmatches its bank transaction).
	ErrMergeOverpaid = errs.New("INVOICE_MERGE_OVERPAID", "together the payments of both invoices pay more than the one to keep; delete the payment recorded twice (or unmatch its bank transaction) first")
	ErrMergeLocked   = errs.New("INVOICE_MERGE_LOCKED", "the invoice to remove, or a payment of it, is booked in a closed year, a filed VAT period or before the books start; it cannot be removed")
)

// CheckMerge allows folding drop into keep (see Merger) as far as the two
// invoices tell. Issued invoices are fixed: drop must be a draft or an
// invoice recorded from elsewhere (both may be deleted; one issued here
// never is), and an issued drop goes only into an issued keep. Both are
// invoices or both credit notes, of one customer and at most one order.
// drop's payments must be in keep's currency and, once on it, not pay it
// more than it is owed. Locks are the caller's check (CheckLocked).
//
// Invoices of two shops are not found for each other: a super admin's
// merge runs past row-level security, so the shop is compared here too.
func CheckMerge(keep, drop Invoice, today time.Time) error {
	switch {
	case keep.TenantID != drop.TenantID:
		return ErrNotFound
	case keep.ID == drop.ID:
		return ErrMergeSame
	case keep.IsCreditNote() != drop.IsCreditNote():
		return ErrMergeKindsDiffer
	case drop.Status == Issued && !drop.External:
		return ErrMergeIssued
	case drop.NumberKept() && !drop.External:
		return ErrNumberKept
	case drop.Status == Issued && keep.Status != Issued:
		return ErrMergeKeepDraft
	case keep.CustomerID != nil && drop.CustomerID != nil && *keep.CustomerID != *drop.CustomerID:
		return ErrMergeCustomers
	case keep.SalesOrderID != nil && drop.SalesOrderID != nil && *keep.SalesOrderID != *drop.SalesOrderID:
		return ErrMergeTwoOrders
	}
	if len(drop.Payments) == 0 {
		return nil
	}
	if keep.Currency != drop.Currency {
		return ErrMergeCurrencies
	}
	both := keep
	both.Payments = append(append([]Payment(nil), keep.Payments...), drop.Payments...)
	if both.Settlement(today).Balance < 0 {
		return ErrMergeOverpaid
	}
	return nil
}

// CheckLocked refuses removing drop when an entry of it, or of what moves
// off it (its payments, their bank transactions), is locked: dated in a
// closed year, a filed VAT period or before the books start. bookedOn are
// the dates of those entries, not reversed. An issued drop dated in a
// closed year or filed VAT period is refused too, posted or not: the
// filed return counted it.
func CheckLocked(drop Invoice, bookedOn []time.Time, lock periods.Lock) error {
	for _, d := range bookedOn {
		if lock.Locked(d) {
			return ErrMergeLocked
		}
	}
	filed := periods.Lock{YearsTo: lock.YearsTo, VATTo: lock.VATTo}
	if drop.Status == Issued && drop.IssueDate != nil && filed.Locked(*drop.IssueDate) {
		return ErrMergeLocked
	}
	return nil
}

// MergedWith is keep with its empty fields filled from drop. An issued
// keep is fixed as it was issued: nothing changes. A draft keep takes
// drop's customer, reference and notes where it has none. It says
// whether anything changed.
func (i Invoice) MergedWith(drop Invoice, now time.Time) (Invoice, bool) {
	out := i
	if i.Status != Draft {
		return out, false
	}
	changed := false
	fill := func(dst *string, v string) {
		if *dst == "" && v != "" {
			*dst, changed = v, true
		}
	}
	if out.CustomerID == nil && drop.CustomerID != nil {
		v := *drop.CustomerID
		out.CustomerID, changed = &v, true
	}
	fill(&out.Reference, drop.Reference)
	fill(&out.Notes, drop.Notes)
	if changed {
		out.UpdatedAt = now
	}
	return out, changed
}

// Merged is what a merge moved onto the invoice kept.
type Merged struct {
	// Payments moved.
	Payments int
	// RemovedFile is drop's original (an invoice recorded from elsewhere)
	// the kept one did not take: its row is gone, its stored file is the
	// caller's to delete. nil for none.
	RemovedFile *ExternalFile
}

// Merger folds one stored invoice into another. Every call runs in the
// caller's tenant transaction.
type Merger interface {
	// Merge moves everything hanging on dropID onto keepID: payments (with
	// their bank matches), bank match proposals, the order and recurring
	// invoice it came from (when keepID has none), the bookkeeping
	// import's links, source ids, custom field values (onto a draft
	// keepID; its own win) and the original (onto an external keepID
	// that has none); then deletes dropID.
	Merge(ctx context.Context, keepID, dropID string) (Merged, error)
}

// Bookings reads the dates of the journal entries, not reversed, that
// sources posted (type:id, as posting names them).
type Bookings interface {
	BookedOn(ctx context.Context, sources []string) ([]time.Time, error)
}
