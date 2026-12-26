package banking_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// lockAs locks the books as l says.
type lockAs struct{ l periods.Lock }

func (f lockAs) Lock(context.Context) (periods.Lock, error) { return f.l, nil }

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func dayp(s string) *time.Time { d := day(s); return &d }

// vatFiled: the third quarter's VAT return is filed.
var vatFiled = periods.Lock{YearsTo: dayp("2025-12-31"), VATTo: dayp("2026-09-30")}

// yearClosed: 2025 is closed, no VAT return of 2026 filed yet.
var yearClosed = periods.Lock{YearsTo: dayp("2025-12-31")}

// #303: a payment dated in a filed VAT period is matched by hand with the
// invoice it pays. The payment keeps the bank's date; posting books it on
// the first open day, which the match tells.
func TestLink_invoiceInAFiledVATPeriod(t *testing.T) {
	svc, d, acc := setupSearch(t)
	svc.WithPeriodLocks(lockAs{vatFiled})
	d.unpaidInvoice("inv-1", "2026-0042")
	tx := txOn(t, svc, acc, day("2026-08-26"), 4210, "Example Buyer", "invoice 2026-0042")

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{InvoiceID: "inv-1"})

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	pays := d.inv.byID["inv-1"].Payments
	require.Len(t, pays, 1)
	assert.Equal(t, day("2026-08-26"), pays[0].PaidOn, "paid on the bank's date")
	assert.Equal(t, tx.ID, *pays[0].BankTransactionID)
	assert.Equal(t, invoices.StatePaid, d.inv.byID["inv-1"].Settlement(now).State)
	assert.Equal(t, dayp("2026-10-01"), m.BookedOn, "booked on the first open day")
}

func TestLink_incomingDocumentInAClosedYear(t *testing.T) {
	svc, d, acc := setupSearch(t)
	svc.WithPeriodLocks(lockAs{yearClosed})
	d.bookedBill("doc-1", "INV-1")
	tx := txOn(t, svc, acc, day("2025-12-20"), -6050, "Example Cloud", "INV-1")

	m, err := svc.Link(shopCtx(), tx.ID, bankingapp.LinkInput{IncomingID: "doc-1"})

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	pays := d.inc.byID["doc-1"].Payments
	require.Len(t, pays, 1)
	assert.Equal(t, day("2025-12-20"), pays[0].PaidOn)
	assert.Equal(t, incoming.StatePaid, d.inc.byID["doc-1"].Settlement(now).State)
	assert.Equal(t, dayp("2026-01-01"), m.BookedOn)
}

// A payment typed in by hand before is linked to its transaction, also in
// a locked period, not recorded a second time.
func TestLink_aWaitingPaymentInALockedPeriodIsLinkedNotAddedTwice(t *testing.T) {
	svc, d, acc := setupSearch(t)
	svc.WithPeriodLocks(lockAs{vatFiled})
	inv := d.unpaidInvoice("inv-1", "2026-0042")
	inv.Payments = []invoices.Payment{{ID: "p-typed", InvoiceID: "inv-1", PaidOn: day("2026-08-26"), AmountMinor: 4210}}
	bill := d.bookedBill("doc-1", "INV-1")
	bill.Payments = []incoming.Payment{{ID: "p-bill", DocumentID: "doc-1", PaidOn: day("2026-08-27"), AmountMinor: 6050}}
	in := txOn(t, svc, acc, day("2026-08-26"), 4210, "Example Buyer", "2026-0042")
	out := txOn(t, svc, acc, day("2026-08-27"), -6050, "Example Cloud", "INV-1")

	_, err := svc.Link(shopCtx(), in.ID, bankingapp.LinkInput{InvoiceID: "inv-1", AmountMinor: 4210})
	require.NoError(t, err)
	_, err = svc.Link(shopCtx(), out.ID, bankingapp.LinkInput{IncomingID: "doc-1", PaymentID: "p-bill"})
	require.NoError(t, err)

	require.Len(t, d.inv.byID["inv-1"].Payments, 1, "one payment, not two")
	assert.Equal(t, in.ID, *d.inv.byID["inv-1"].Payments[0].BankTransactionID)
	require.Len(t, d.inc.byID["doc-1"].Payments, 1)
	assert.Equal(t, out.ID, *d.inc.byID["doc-1"].Payments[0].BankTransactionID)
}

// BookedOn is there only for a transaction dated in a closed year or a
// filed VAT period: not on an open day, not before the books start (that
// is not booked at all), not without period locks.
func TestMatches_bookedOnOnlyWhenTheDateIsLocked(t *testing.T) {
	svc, d, acc := setupSearch(t)
	d.unpaidInvoice("inv-1", "2026-0042")
	old := txOn(t, svc, acc, day("2026-09-30"), 4210, "Example Buyer", "old")
	open := txOn(t, svc, acc, day("2026-10-01"), 4210, "Example Buyer", "new")
	early := txOn(t, svc, acc, day("2024-06-01"), 4210, "Example Buyer", "early")

	m, err := svc.GetMatches(shopCtx(), old.ID)
	require.NoError(t, err)
	assert.Nil(t, m.BookedOn, "no locks: nothing moves")

	svc.WithPeriodLocks(lockAs{vatFiled})
	m, err = svc.GetMatches(shopCtx(), old.ID)
	require.NoError(t, err)
	assert.Equal(t, dayp("2026-10-01"), m.BookedOn, "the filed period's last day is locked")
	m, err = svc.GetMatches(shopCtx(), open.ID)
	require.NoError(t, err)
	assert.Nil(t, m.BookedOn)

	svc.WithPeriodLocks(lockAs{periods.Lock{BooksFrom: dayp("2025-01-01")}})
	m, err = svc.GetMatches(shopCtx(), early.ID)
	require.NoError(t, err)
	assert.Nil(t, m.BookedOn, "before the books start is not a filed period")
}

// The payment search tells for each transaction where its match is booked.
func TestSearchPayments_bookedOnForALockedTransaction(t *testing.T) {
	svc, d, acc := setupSearch(t)
	svc.WithPeriodLocks(lockAs{vatFiled})
	d.unpaidInvoice("inv-1", "2026-0042")
	old := txOn(t, svc, acc, day("2026-08-26"), 4210, "Example Buyer", "2026-0042")
	recent := txOn(t, svc, acc, now, 4210, "Example Buyer", "2026-0042")

	got, err := svc.SearchPayments(shopCtx(), bankingapp.PaymentSearchInput{InvoiceID: "inv-1"})

	require.NoError(t, err)
	booked := map[string]*time.Time{}
	for _, f := range got.Results {
		booked[f.ID] = f.BookedOn
	}
	require.Contains(t, booked, old.ID)
	assert.Equal(t, dayp("2026-10-01"), booked[old.ID])
	assert.Nil(t, booked[recent.ID])
	require.NotEmpty(t, got.Suggestions)
	for _, s := range got.Suggestions {
		if s.ID == old.ID {
			assert.Equal(t, dayp("2026-10-01"), s.BookedOn)
		} else {
			assert.Nil(t, s.BookedOn)
		}
	}
}

// Confirming a proposal and undoing a match follow the same rule as a
// match by hand.
func TestConfirmProposalAndUnlink_inAFiledVATPeriod(t *testing.T) {
	svc, d, p, acc := setupProposals(t)
	svc.WithPeriodLocks(lockAs{vatFiled})
	d.issuedInvoice("inv-1", "2026-0001")
	tx := txOn(t, svc, acc, day("2026-08-26"), 12100, "J. Voorbeeld", "Factuur 2026-0001")
	open := p.open()
	require.Len(t, open, 1)

	m, err := svc.ConfirmProposal(shopCtx(), open[0].ID)

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	assert.Equal(t, dayp("2026-10-01"), m.BookedOn)
	require.Len(t, d.inv.byID["inv-1"].Payments, 1)
	assert.Equal(t, day("2026-08-26"), d.inv.byID["inv-1"].Payments[0].PaidOn)

	m, err = svc.Unlink(shopCtx(), tx.ID, bankingapp.UnlinkInput{PaymentID: m.Payments[0].PaymentID})

	require.NoError(t, err)
	assert.Equal(t, banking.Unmatched, m.Transaction.State())
	assert.Empty(t, d.inv.byID["inv-1"].Payments)
	assert.Equal(t, dayp("2026-10-01"), m.BookedOn, "the reversal lands on the first open day too")
}
