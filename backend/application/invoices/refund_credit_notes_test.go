package invoices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// A refund recorded after the invoice was issued (#295, PR 3): a draft
// credit note of only the refunded units.

// The credit links of memRefunds, as the repository keeps them.

func (m *memRefunds) LockByID(ctx context.Context, id string) (*oms.SalesOrderRefund, error) {
	return m.FindByID(ctx, id)
}

func (m *memRefunds) LinkCreditNote(_ context.Context, refundID, invoiceID string, creditNoteID *string) (bool, error) {
	for i, r := range m.list {
		if r.ID != refundID || r.CreditNoteID != nil || (r.InvoiceID != nil && *r.InvoiceID != invoiceID) {
			continue
		}
		if creditNoteID != nil {
			note, ok := m.inv.byID[*creditNoteID]
			if !ok || note.CreditsInvoiceID == nil || *note.CreditsInvoiceID != invoiceID {
				return false, nil
			}
			m.list[i].CreditNoteID = str(*creditNoteID)
		}
		m.list[i].InvoiceID, m.list[i].AfterInvoiceIssued = str(invoiceID), true
		return true, nil
	}
	return false, nil
}

func (m *memRefunds) UnlinkCreditNote(_ context.Context, noteID string) (oms.SalesOrderRefunds, error) {
	var out oms.SalesOrderRefunds
	for i, r := range m.list {
		if r.CreditNoteID != nil && *r.CreditNoteID == noteID {
			m.list[i].CreditNoteID = nil
			out = append(out, m.list[i])
		}
	}
	return out, nil
}

func (m *memRefunds) DraftCreditNoteOf(_ context.Context, invoiceID string) (string, error) {
	for _, r := range m.list {
		if r.CreditNoteID == nil || r.InvoiceID == nil || *r.InvoiceID != invoiceID {
			continue
		}
		if note, ok := m.inv.byID[*r.CreditNoteID]; ok && note.Status == invoices.Draft {
			return note.ID, nil
		}
	}
	return "", nil
}

// afterIssue refunds quantity units of the line from a packing change,
// once the invoice was issued.
func (s *refundSetup) afterIssue(id, lineID string, quantity int64) oms.SalesOrderRefund {
	r := s.refund(id, lineID, quantity)
	s.refunds.list[len(s.refunds.list)-1].SourceChangeID = str("change-" + id)
	r.SourceChangeID = str("change-" + id)
	return r
}

func (s *refundSetup) refundByID(id string) oms.SalesOrderRefund {
	for _, r := range s.refunds.list {
		if r.ID == id {
			return r
		}
	}
	return oms.SalesOrderRefund{}
}

// creditNotesOf are the stored credit notes of the invoice.
func (s *refundSetup) creditNotesOf(invoiceID string) []invoices.Invoice {
	var out []invoices.Invoice
	for _, inv := range s.d.repo.byID {
		if inv.CreditsInvoiceID != nil && *inv.CreditsInvoiceID == invoiceID {
			out = append(out, inv)
		}
	}
	return out
}

// The issue's example: issued for 32.70, then Product B refunded. One
// draft credit note of -5.45; the invoice is as issued. Run again, nothing
// more.
func TestRefundChanged_aRefundAfterIssueGetsOneDraftCreditNote(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	require.Equal(t, int64(3270), inv.Totals().Gross)
	s.afterIssue("r-1", "li-b", 1)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"), "a retry")

	notes := s.creditNotesOf(inv.ID)
	require.Len(t, notes, 1, "a retry makes no second one")
	note := notes[0]
	assert.Equal(t, invoices.Draft, note.Status)
	totals := note.Totals()
	assert.Equal(t, int64(-545), totals.Gross)
	assert.Equal(t, int64(-500), totals.Net)
	assert.Equal(t, int64(-45), totals.VAT)
	require.Len(t, note.Lines, 1, "only the refunded units")
	assert.Equal(t, "Product B", note.Lines[0].Description)
	assert.Equal(t, int64(-1000), note.Lines[0].QuantityMilli)
	assert.Equal(t, "sales_low", *note.Lines[0].VATCodeID)

	got := s.invoice(t)
	assert.Equal(t, int64(3270), got.Totals().Gross, "the issued invoice never changes")
	assert.Equal(t, []int64{3270}, paymentsOf(got))
	r := s.refundByID("r-1")
	assert.Equal(t, inv.ID, *r.InvoiceID)
	assert.Equal(t, note.ID, *r.CreditNoteID)
	assert.True(t, r.AfterInvoiceIssued)
	assert.Nil(t, r.InvoicePaymentID, "not paid back yet")

	credited := eventsOf(s.d.outbox, events.InvoiceRefundCredited.Subject)
	require.Len(t, credited, 1)
	assert.Equal(t, note.ID, credited[0].Payload["entity_id"])
	assert.Equal(t, true, credited[0].Data()["created"])
	assert.Equal(t, false, credited[0].Data()["by_hand"])
	linked := eventsOf(s.d.outbox, events.SalesOrderRefundLinked.Subject)
	require.Len(t, linked, 1)
	assert.Equal(t, [2]any{nil, note.ID}, linked[0].Changes()["credit_note_id"])
	assert.Equal(t, [2]any{nil, inv.ID}, linked[0].Changes()["invoice_id"])
	created := 0
	for _, e := range eventsOf(s.d.outbox, events.InvoiceCreated.Subject) {
		if e.Data()["credits_invoice_id"] == inv.ID {
			created++
		}
	}
	assert.Equal(t, 1, created)
}

// Paid back after the credit note was made: the payment goes on the
// invoice. Once the credit note is issued the invoice is settled.
func TestRefundChanged_paidBackAfterTheCreditNoteGoesOnTheInvoice(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	note := s.creditNotesOf(inv.ID)[0]
	_, err := svc.IssueByHand(shopCtx(), note.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.StateRefundDue, s.invoice(t).Settlement(today).State, "5.45 to pay back")

	s.refunds.pay("r-1", today)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"), "a replay")

	got := s.invoice(t)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(got))
	settled := got.Settlement(today)
	assert.Equal(t, int64(0), settled.Balance)
	assert.Equal(t, invoices.StatePaid, settled.State)
	assert.Equal(t, got.Payments[1].ID, *s.refundByID("r-1").InvoicePaymentID)
	assert.Len(t, s.creditNotesOf(inv.ID), 1)
}

// Paid back before the credit note was made (the provider paid it at
// once): the note and the payment both, at once.
func TestRefundChanged_paidBackBeforeTheCreditNote(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	assert.Len(t, s.creditNotesOf(inv.ID), 1)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(s.invoice(t)))
}

// One draft credit note covers several refunds of the invoice; once it
// is issued, the next refund gets a draft of its own.
func TestRefundChanged_aLaterRefundJoinsTheDraftCreditNote(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	s.afterIssue("r-2", "li-a", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-2"))

	notes := s.creditNotesOf(inv.ID)
	require.Len(t, notes, 1)
	assert.Len(t, notes[0].Lines, 2)
	assert.Equal(t, int64(-545-1090), notes[0].Totals().Gross)
	assert.Equal(t, notes[0].ID, *s.refundByID("r-2").CreditNoteID)
	credited := eventsOf(s.d.outbox, events.InvoiceRefundCredited.Subject)
	require.Len(t, credited, 2)
	assert.Equal(t, false, credited[1].Data()["created"])
	assert.Equal(t, [2]any{float64(1), float64(2)}, credited[1].Changes()["line_count"])

	_, err := svc.IssueByHand(shopCtx(), notes[0].ID)
	require.NoError(t, err)
	s.afterIssue("r-3", "li-a", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-3"))
	assert.Len(t, s.creditNotesOf(inv.ID), 2, "an issued credit note is not added to")
}

// Two refunds, one before and one after the invoice: each counted once.
// The invoice is net of the first, the credit note credits the second,
// and the repair finds nothing to put right.
func TestRefunds_beforeAndAfterIssueEachCountedOnce(t *testing.T) {
	s := exampleOrder()
	s.refund("r-before", "li-b", 1)
	svc, inv := s.issuedByHandWith(t)
	require.Equal(t, int64(2725), inv.Totals().Gross)
	s.afterIssue("r-after", "li-a", 1)

	require.NoError(t, svc.RefundChanged(shopCtx(), "r-after"))
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-before"))

	notes := s.creditNotesOf(inv.ID)
	require.Len(t, notes, 1)
	assert.Equal(t, int64(-1090), notes[0].Totals().Gross, "only the refund after")
	assert.Nil(t, s.refundByID("r-before").CreditNoteID)
	assert.False(t, s.refundByID("r-before").AfterInvoiceIssued)
	assert.Equal(t, int64(2725), s.invoice(t).Totals().Gross)

	report, err := s.repairService(t).OrderTotalRepair(shopCtx())
	require.NoError(t, err)
	assert.Empty(t, report.Cases, "the invoice agrees with its order")

	_, err = svc.IssueByHand(shopCtx(), notes[0].ID)
	require.NoError(t, err)
	s.refunds.pay("r-before", today)
	s.refunds.pay("r-after", today)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-before"))
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-after"))
	got := s.invoice(t)
	assert.Equal(t, []int64{3270, -545, -1090}, paymentsOf(got))
	assert.Equal(t, int64(0), got.Settlement(today).Balance)
}

// A refund read in from before refunds were recorded may have been
// credited elsewhere: none is made by itself. The shop can make it.
func TestRefundChanged_aBackfilledRefundIsCreditedByHandOnly(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.refund("r-old", "li-b", 1)

	require.NoError(t, svc.RefundChanged(shopCtx(), "r-old"))
	assert.Empty(t, s.creditNotesOf(inv.ID))
	assert.Nil(t, s.refundByID("r-old").InvoiceID)

	note, err := svc.MakeRefundCreditNote(shopCtx(), "r-old")
	require.NoError(t, err)
	assert.Equal(t, int64(-545), note.Totals().Gross)
	assert.Equal(t, inv.ID, *note.CreditsInvoiceID)
	r := s.refundByID("r-old")
	assert.Equal(t, note.ID, *r.CreditNoteID)
	assert.Equal(t, inv.ID, *r.InvoiceID)
	credited := eventsOf(s.d.outbox, events.InvoiceRefundCredited.Subject)
	require.Len(t, credited, 1)
	assert.Equal(t, true, credited[0].Data()["by_hand"])

	_, err = svc.MakeRefundCreditNote(shopCtx(), "r-old")
	assert.ErrorIs(t, err, oms.ErrRefundCredited, "made once")
}

// Made by hand for a refund paid back already: its payment goes on the
// invoice with it.
func TestMakeRefundCreditNote_aRefundPaidBackGetsItsPayment(t *testing.T) {
	s := exampleOrder()
	svc, _ := s.issuedByHandWith(t)
	s.refund("r-old", "li-b", 1)
	s.refunds.pay("r-old", today)

	_, err := svc.MakeRefundCreditNote(shopCtx(), "r-old")

	require.NoError(t, err)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(s.invoice(t)))
}

// An invoice whose lines the shop typed by hand is the shop's to credit:
// the refund is linked to it, due for a credit note made by hand.
func TestRefundChanged_anInvoiceEditedByHandIsCreditedByHand(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	edited := s.d.repo.byID[inv.ID]
	edited.LinesEdited = true
	s.d.repo.byID[inv.ID] = edited
	s.afterIssue("r-1", "li-b", 1)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	assert.Empty(t, s.creditNotesOf(inv.ID))
	r := s.refundByID("r-1")
	assert.True(t, r.CreditNoteDue())
	assert.Equal(t, inv.ID, *r.InvoiceID)
	linked := eventsOf(s.d.outbox, events.SalesOrderRefundLinked.Subject)
	require.Len(t, linked, 1)
	assert.Equal(t, [2]any{false, true}, linked[0].Changes()["after_invoice_issued"])

	note, err := s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
	require.NoError(t, err)
	assert.Equal(t, int64(-545), note.Totals().Gross)
}

// A refund whose line was removed from the order cannot be credited as
// charged: it is due, for the shop to credit by hand.
func TestRefundChanged_aRefundWithoutItsLineIsDue(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	s.refunds.list[0].LineItemID = nil

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	assert.Empty(t, s.creditNotesOf(inv.ID))
	assert.True(t, s.refundByID("r-1").CreditNoteDue())
	_, err := s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
	assert.ErrorIs(t, err, oms.ErrRefundLineGone)
}

// Deleting the draft credit note unlinks its refunds: they stay, due for
// a credit note, and are not credited again by themselves.
func TestDeleteDraft_aCreditNoteLetsGoOfItsRefunds(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	note := s.creditNotesOf(inv.ID)[0]

	require.NoError(t, svc.DeleteDraft(shopCtx(), note.ID))

	r := s.refundByID("r-1")
	assert.Nil(t, r.CreditNoteID)
	assert.True(t, r.CreditNoteDue(), "open for that part again")
	assert.Equal(t, inv.ID, *r.InvoiceID)
	unlinked := eventsOf(s.d.outbox, events.SalesOrderRefundUnlinked.Subject)
	require.Len(t, unlinked, 1)
	assert.Equal(t, [2]any{note.ID, nil}, unlinked[0].Changes()["credit_note_id"])
	assert.Equal(t, inv.ID, unlinked[0].Data()["invoice_id"])

	s.refunds.pay("r-1", today)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	assert.Empty(t, s.creditNotesOf(inv.ID), "deleted on purpose: not made again")
	assert.Equal(t, []int64{3270, -545}, paymentsOf(s.invoice(t)), "its payment still goes on the invoice")

	again, err := svc.MakeRefundCreditNote(shopCtx(), "r-1")
	require.NoError(t, err)
	assert.Equal(t, again.ID, *s.refundByID("r-1").CreditNoteID)
}

func TestMakeRefundCreditNote_refusals(t *testing.T) {
	t.Run("no invoice", func(t *testing.T) {
		s := exampleOrder()
		s.refund("r-1", "li-b", 1)
		_, err := s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
		assert.ErrorIs(t, err, oms.ErrRefundNoIssuedInvoice)
	})
	t.Run("a draft invoice leaves it out by itself", func(t *testing.T) {
		s := exampleOrder()
		_, err := s.service(t).FromOrder(shopCtx(), "order-1")
		require.NoError(t, err)
		s.refund("r-1", "li-b", 1)
		_, err = s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
		assert.ErrorIs(t, err, oms.ErrRefundNoIssuedInvoice)
	})
	t.Run("the invoice was made without it", func(t *testing.T) {
		s := exampleOrder()
		s.refund("r-1", "li-b", 1)
		s.issuedByHandWith(t)
		_, err := s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
		assert.ErrorIs(t, err, oms.ErrRefundInInvoice)
	})
	t.Run("nothing to give back", func(t *testing.T) {
		s := exampleOrder()
		s.issuedByHandWith(t)
		s.refund("r-1", "li-b", 1)
		s.refunds.list[0].AmountMinorUnits = 0
		_, err := s.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
		assert.ErrorIs(t, err, oms.ErrRefundNothingToCredit)
	})
	t.Run("no such refund", func(t *testing.T) {
		s := exampleOrder()
		_, err := s.service(t).MakeRefundCreditNote(shopCtx(), "gone")
		assert.ErrorIs(t, err, oms.ErrSalesOrderRefundNotFound)
	})
	t.Run("not set up", func(t *testing.T) {
		s := exampleOrder()
		_, err := s.settleSetup.service(t).MakeRefundCreditNote(shopCtx(), "r-1")
		assert.ErrorIs(t, err, appinvoices.ErrRefundCreditsOff)
	})
}

// failingCredits fails one of the credit links.
type failingCredits struct {
	*memRefunds
	lock, link, unlink, draft error
}

func (f failingCredits) LockByID(ctx context.Context, id string) (*oms.SalesOrderRefund, error) {
	if f.lock != nil {
		return nil, f.lock
	}
	return f.memRefunds.LockByID(ctx, id)
}

func (f failingCredits) LinkCreditNote(ctx context.Context, refundID, invoiceID string, noteID *string) (bool, error) {
	if f.link != nil {
		return false, f.link
	}
	return f.memRefunds.LinkCreditNote(ctx, refundID, invoiceID, noteID)
}

func (f failingCredits) UnlinkCreditNote(ctx context.Context, noteID string) (oms.SalesOrderRefunds, error) {
	if f.unlink != nil {
		return nil, f.unlink
	}
	return f.memRefunds.UnlinkCreditNote(ctx, noteID)
}

func (f failingCredits) DraftCreditNoteOf(ctx context.Context, invoiceID string) (string, error) {
	if f.draft != nil {
		return "", f.draft
	}
	return f.memRefunds.DraftCreditNoteOf(ctx, invoiceID)
}

// A failing link fails the whole run: the consumer retries it, and no
// credit note is left behind (one transaction).
func TestRefundChanged_aFailingCreditLinkIsReported(t *testing.T) {
	boom := errors.New("boom")
	for name, f := range map[string]failingCredits{
		"lock": {lock: boom}, "link": {link: boom}, "draft": {draft: boom},
	} {
		t.Run(name, func(t *testing.T) {
			s := exampleOrder()
			_, _ = s.issuedByHandWith(t)
			s.afterIssue("r-1", "li-b", 1)
			f.memRefunds = s.refunds
			svc := s.service(t).WithRefundCredits(f)
			assert.ErrorIs(t, svc.RefundChanged(shopCtx(), "r-1"), boom)
		})
	}
}

func TestDeleteDraft_aFailingUnlinkKeepsTheCreditNote(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	note := s.creditNotesOf(inv.ID)[0]
	boom := errors.New("boom")

	err := s.service(t).WithRefundCredits(failingCredits{memRefunds: s.refunds, unlink: boom}).DeleteDraft(shopCtx(), note.ID)

	assert.ErrorIs(t, err, boom)
	assert.Len(t, s.creditNotesOf(inv.ID), 1)
}

// repairService is the service with the order total repair, reading the
// order's refunds.
func (s *refundSetup) repairService(t *testing.T) *appinvoices.Service {
	store := &repairStore{d: s.d, booked: map[string]time.Time{}, refunds: s.refunds}
	return s.service(t).WithOrderRepair(appinvoices.OrderRepair{Store: store, Bookings: store, Locks: fakeLocks(periods.Lock{})})
}

// A refunded shipping line without a name of its own is worded in the
// credit note's language, as on the invoice.
func TestRefundChanged_aRefundedShippingLineIsWorded(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-s", 1)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	note := s.creditNotesOf(inv.ID)[0]
	assert.Equal(t, "Shipping", note.Lines[0].Description)
	assert.Equal(t, int64(-545), note.Totals().Gross)
}

// An invoice credited in full already (by hand) has nothing left to
// credit: the refund is due, for the shop to see to.
func TestRefundChanged_aFullyCreditedInvoiceLeavesTheRefundDue(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	full, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	_, err = svc.IssueByHand(shopCtx(), full.ID)
	require.NoError(t, err)
	s.afterIssue("r-1", "li-b", 1)

	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))

	assert.Len(t, s.creditNotesOf(inv.ID), 1, "no second credit note")
	assert.True(t, s.refundByID("r-1").CreditNoteDue())
	_, err = svc.MakeRefundCreditNote(shopCtx(), "r-1")
	assert.ErrorIs(t, err, invoices.ErrNothingToCredit)
}

// Merged into a credit note of another invoice, a refund's draft credit
// note lets go of its refunds; into one of the same invoice they go along
// (the repository moves them).
func TestMerge_aRefundCreditNoteIntoAnotherInvoicesLetsGoOfItsRefunds(t *testing.T) {
	s := exampleOrder()
	svc, inv := s.issuedByHandWith(t)
	s.afterIssue("r-1", "li-b", 1)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	refundNote := s.creditNotesOf(inv.ID)[0]

	same, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	other, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	_, err = svc.IssueByHand(shopCtx(), other.ID)
	require.NoError(t, err)
	otherNote, err := svc.CreateCreditNote(shopCtx(), other.ID)
	require.NoError(t, err)
	m := &memDedupe{repo: s.d.repo, booked: map[string]time.Time{}}
	dedupe := svc.WithDedupe(appinvoices.Dedupe{Store: m, Merger: m, Bookings: m, Locks: m})

	_, err = dedupe.Merge(shopCtx(), same.ID, refundNote.ID)
	require.NoError(t, err)
	assert.Empty(t, eventsOf(s.d.outbox, events.SalesOrderRefundUnlinked.Subject), "same invoice: they go along")

	s.refunds.list[0].CreditNoteID = str(same.ID) // as the repository moved it
	_, err = dedupe.Merge(shopCtx(), otherNote.ID, same.ID)
	require.NoError(t, err)
	assert.Len(t, eventsOf(s.d.outbox, events.SalesOrderRefundUnlinked.Subject), 1)
	assert.True(t, s.refundByID("r-1").CreditNoteDue())
}

// #335: items added with a price came off the refund, so less is paid
// back -- the credit note still credits every refunded item.
func TestRefundChanged_aRefundLessTheAddedItemsCreditsAllItsItems(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	r := s.afterIssue("r-1", "li-b", 1)
	last := len(s.refunds.list) - 1
	s.refunds.list[last].GoodsMinorUnits, s.refunds.list[last].AmountMinorUnits = r.AmountMinorUnits, 100

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	notes := s.creditNotesOf(inv.ID)
	require.Len(t, notes, 1)
	assert.Equal(t, int64(-545), notes[0].Totals().Gross, "the item's whole value, not the 1.00 paid back")
}
