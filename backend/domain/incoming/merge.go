package incoming

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
)

var (
	ErrMergeSame   = errs.New("INCOMING_MERGE_SAME", "a document cannot be merged with itself")
	ErrMergeLocked = errs.New("INCOMING_MERGE_LOCKED", "the document to remove, or a payment of it, is booked in a closed year, a filed VAT period or before the books start; keep that one and merge the other into it")
	// ErrUnbookLocked: unbooking reverses the entry, which a locked period
	// cannot take (CheckLocked's call).
	ErrUnbookLocked = errs.New("INCOMING_UNBOOK_LOCKED", "the document is booked in a closed year or a filed VAT period; it cannot be unbooked: book a correction instead")
	// ErrUnbookHasAssets: the assets would hang on a draft that can go.
	ErrUnbookHasAssets = errs.New("INCOMING_UNBOOK_HAS_ASSETS", "fixed assets were made from the lines of this document; delete those assets first")
	// ErrUnbookInBatch: the batch would pay a draft.
	ErrUnbookInBatch = errs.New("INCOMING_UNBOOK_IN_BATCH", "the document is in a supplier payment batch; take it out of the batch first")
	// ErrMergePaymentsOnDraft: payments need a booked document to pay.
	ErrMergePaymentsOnDraft = errs.New("INCOMING_MERGE_PAYMENTS_ON_DRAFT", "the document to remove has payments and the one to keep is not a booked invoice, receipt or credit note; keep the other one")
	ErrMergeKindsDiffer     = errs.New("INCOMING_MERGE_KINDS_DIFFER", "the document to remove has payments; they cannot move onto a credit note from an invoice or receipt, or the other way round")
	ErrMergeCurrencies      = errs.New("INCOMING_MERGE_CURRENCIES_DIFFER", "the document to remove has payments in another currency than the one to keep")
	// ErrMergeOverpaid: payments are never dropped silently; the shop
	// deletes the one recorded twice (or unmatches its bank transaction).
	ErrMergeOverpaid  = errs.New("INCOMING_MERGE_OVERPAID", "together the payments of both documents pay more than the one to keep; delete the payment recorded twice (or unmatch its bank transaction) first")
	ErrMergeTwoOrders = errs.New("INCOMING_MERGE_TWO_ORDERS", "both documents are the invoice of a purchase order's receiving; they cannot be merged")
	ErrMergeSameBatch = errs.New("INCOMING_MERGE_SAME_BATCH", "both documents are in one supplier payment batch; take one out of the batch first")
	ErrMergeAssets    = errs.New("INCOMING_MERGE_HAS_ASSETS", "fixed assets were made from the lines of the document to remove; keep that one and merge the other into it")
)

// CheckMerge allows folding drop into keep (see MergedWith) as far as the
// two documents tell: drop's payments must fit keep, which is booked and
// payable, of the same sign and currency, and not paid more than its
// total once they are on it. Locks, batches and assets are the caller's
// checks (CheckLocked, Merger).
//
// Documents of two shops are not found for each other: a super admin's
// merge runs past row-level security, so the shop is compared here too.
func CheckMerge(keep, drop Document, today time.Time) error {
	if keep.TenantID != drop.TenantID {
		return ErrNotFound
	}
	if keep.ID == drop.ID {
		return ErrMergeSame
	}
	if keep.ReceivingRecordID != nil && drop.ReceivingRecordID != nil {
		return ErrMergeTwoOrders
	}
	if len(drop.Payments) == 0 {
		return nil
	}
	switch {
	case keep.Status != Booked || !keep.Kind.Payable():
		return ErrMergePaymentsOnDraft
	case keep.Kind.Sign() != drop.Kind.Sign():
		return ErrMergeKindsDiffer
	case keep.Currency != drop.Currency:
		return ErrMergeCurrencies
	}
	both := keep
	both.Payments = append(append([]Payment(nil), keep.Payments...), drop.Payments...)
	if both.Settlement(today).State == StateOverpaid {
		return ErrMergeOverpaid
	}
	return nil
}

// CheckLocked refuses removing drop when its own booking, or an entry of
// what moves off it (its payments, their bank transactions), is locked:
// dated in a closed year, a filed VAT period or before the books start.
// bookedOn are the dates of those entries, not reversed. A booked drop
// dated in a closed year or filed VAT period is refused too, posted or
// not: the filed return counted it. A drop dated before the books start
// with no entries at all (none of its own, none of what moves off it) is
// not refused: no return of these books counted it.
func CheckLocked(drop Document, bookedOn []time.Time, lock periods.Lock) error {
	if len(bookedOn) == 0 && drop.DocumentDate != nil && lock.BooksFrom != nil && drop.DocumentDate.Before(*lock.BooksFrom) {
		return nil
	}
	for _, d := range bookedOn {
		if lock.Locked(d) {
			return ErrMergeLocked
		}
	}
	filed := periods.Lock{YearsTo: lock.YearsTo, VATTo: lock.VATTo}
	if drop.Status == Booked && drop.DocumentDate != nil && filed.Locked(*drop.DocumentDate) {
		return ErrMergeLocked
	}
	return nil
}

// MergedWith is keep with its empty fields filled from drop. keep's own
// fields and lines stay. A booked keep is fixed: only its notes are
// filled. A draft keep also takes drop's supplier, reference, dates, and,
// when it has no lines, drop's lines with their currency and prices. It
// says whether anything changed.
func (d Document) MergedWith(drop Document, now time.Time) (Document, bool) {
	out := d
	changed := false
	fill := func(dst *string, v string) {
		if *dst == "" && v != "" {
			*dst, changed = v, true
		}
	}
	fill(&out.Notes, drop.Notes)
	if d.Status != Draft {
		if changed {
			out.UpdatedAt = now
		}
		return out, changed
	}
	if out.SupplierID == nil && drop.SupplierID != nil {
		v := *drop.SupplierID
		out.SupplierID, out.SupplierName, changed = &v, drop.SupplierName, true
	}
	fill(&out.Reference, drop.Reference)
	if out.Kind == CreditNote {
		fill(&out.CorrectsReference, drop.CorrectsReference)
	}
	if out.DocumentDate == nil && drop.DocumentDate != nil {
		v := *drop.DocumentDate
		out.DocumentDate, changed = &v, true
	}
	if out.DueDate == nil && drop.DueDate != nil && (out.DocumentDate == nil || !drop.DueDate.Before(*out.DocumentDate)) {
		v := *drop.DueDate
		out.DueDate, changed = &v, true
	}
	if len(out.Lines) == 0 && len(drop.Lines) > 0 && out.Kind != General {
		out.Lines = append([]Line(nil), drop.Lines...)
		out.Currency, out.PricesIncludeTax = drop.Currency, drop.PricesIncludeTax
		if out.FXRateMicros == nil && drop.FXRateMicros != nil {
			v := *drop.FXRateMicros
			out.FXRateMicros = &v
		}
		changed = true
	}
	if changed {
		out.UpdatedAt = now
	}
	return out, changed
}

// Merged is what a merge moved onto the document kept.
type Merged struct {
	// Removed are drop's files the kept one had already (by sha256):
	// their rows are gone, their stored files are the caller's to delete.
	Removed []Attachment
	// Files are drop's files moved onto the kept one.
	Files int
}

// Merger folds one stored document into another. Every call runs in the
// caller's tenant transaction.
type Merger interface {
	// Merge moves everything hanging on dropID onto keepID: payments,
	// bank match proposals, payment batch items, files (not one the kept
	// one has already), the purchase order receiving and mail (when keepID
	// has none; a mail it has already becomes a source id), the
	// bookkeeping import's links, source ids, custom field values (keepID's
	// own win), supplier memories and readings learnt from it; then
	// deletes dropID. ErrMergeSameBatch, ErrMergeAssets refuse it.
	Merge(ctx context.Context, keepID, dropID string) (Merged, error)
}

// Bookings reads the dates of the journal entries, not reversed, that
// sources posted (type:id, as posting names them).
type Bookings interface {
	BookedOn(ctx context.Context, sources []string) ([]time.Time, error)
}
