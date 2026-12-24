package oms

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// A refund recorded once its order's invoice was issued (#295) is not in
// that invoice: the issued invoice never changes, a credit note credits
// the refunded units. Such a refund names the invoice (its negative
// payment goes there, ErrPaymentOnCreditNote) and the credit note made
// for it, and is AfterInvoiceIssued. Deleting that credit note leaves the
// refund AfterInvoiceIssued without one: due for a credit note again, made
// by hand only.

var (
	// ErrRefundCredited: a credit note credits the refund already.
	ErrRefundCredited = errs.New("SALES_ORDER_REFUND_CREDITED", "a credit note credits this refund already")
	// ErrRefundInInvoice: the order's invoice was made without the
	// refunded units, so there is nothing to credit.
	ErrRefundInInvoice = errs.New("SALES_ORDER_REFUND_IN_INVOICE", "the invoice was made without this refunded item: there is nothing to credit")
	// ErrRefundNoIssuedInvoice: the order has no issued invoice to
	// credit; a draft leaves the item out by itself.
	ErrRefundNoIssuedInvoice = errs.New("SALES_ORDER_REFUND_NO_ISSUED_INVOICE", "the order has no issued invoice to credit this refund on")
	// ErrRefundNothingToCredit: the refund gives back no money.
	ErrRefundNothingToCredit = errs.New("SALES_ORDER_REFUND_NOTHING_TO_CREDIT", "this refund gives back no money: there is nothing to credit")
	// ErrRefundLineGone: the refunded line was removed from the order, so
	// what it charged is not known any more.
	ErrRefundLineGone = errs.New("SALES_ORDER_REFUND_LINE_GONE", "the refunded line was removed from the order: credit it on the invoice by hand")
)

// CreditNoteDue reports a refund recorded after its invoice was issued
// that no credit note credits (any more).
func (r SalesOrderRefund) CreditNoteDue() bool {
	return r.AfterInvoiceIssued && r.CreditNoteID == nil
}

// CreditsItself says whether the refund, found against its order's issued
// invoice, gets its credit note made by itself: recorded from a pick or
// pack change (SourceChangeID) and linked to nothing yet. One read in
// from before refunds were recorded (the backfill, no SourceChangeID) may
// have been credited elsewhere, and one deleted from its credit note was
// deleted on purpose: those are credited by hand only.
func (r SalesOrderRefund) CreditsItself() bool {
	return r.SourceChangeID != nil && r.InvoiceID == nil && r.CreditNoteID == nil
}

// CheckCreditable says whether a credit note can be made for the refund:
// nil, or why not. Whether the order's invoice is issued is the caller's.
func (r SalesOrderRefund) CheckCreditable() error {
	switch {
	case r.CreditNoteID != nil:
		return ErrRefundCredited
	case r.InvoiceID != nil && !r.AfterInvoiceIssued:
		return ErrRefundInInvoice
	case r.AmountMinorUnits <= 0:
		return ErrRefundNothingToCredit
	case r.LineItemID == nil:
		return ErrRefundLineGone
	}
	return nil
}

// AfterInvoiceIssued are the refunds recorded after their invoice was
// issued: not in it, credited (or to be) by a credit note.
func (rs SalesOrderRefunds) AfterInvoiceIssued() SalesOrderRefunds {
	var out SalesOrderRefunds
	for _, r := range rs {
		if r.AfterInvoiceIssued {
			out = append(out, r)
		}
	}
	return out
}

// SalesOrderRefundCredits links refunds to the credit notes made for them.
// A link names only a document of the refund's own shop, and only a credit
// note of the refund's own invoice. Every method runs in the caller's
// tenant.WithTenant transaction.
type SalesOrderRefundCredits interface {
	// LockByID is one refund, locked for the transaction, so two runs
	// never both credit it; ErrSalesOrderRefundNotFound when there is
	// none.
	LockByID(ctx context.Context, refundID string) (*SalesOrderRefund, error)
	// LinkCreditNote records the refund as recorded after invoiceID was
	// issued (AfterInvoiceIssued), on that invoice, credited by
	// creditNoteID -- nil leaves it due for one. false: the refund has a
	// credit note already, names another invoice, or invoiceID is not its
	// order's (or creditNoteID not a credit note of invoiceID).
	LinkCreditNote(ctx context.Context, refundID, invoiceID string, creditNoteID *string) (bool, error)
	// UnlinkCreditNote takes creditNoteID off the refunds it credits,
	// which stay due for one, and returns them as they are now.
	UnlinkCreditNote(ctx context.Context, creditNoteID string) (SalesOrderRefunds, error)
	// DraftCreditNoteOf is the newest draft credit note that credits a
	// refund recorded on invoiceID; "" when there is none.
	DraftCreditNoteOf(ctx context.Context, invoiceID string) (string, error)
}
