package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// #337: an item added after the invoice was issued (packing finished after
// the carrier scan).

// memAdded keeps the added lines as the repository does.
type memAdded struct{ rows []invoices.AddedLine }

func (m *memAdded) Add(_ context.Context, l invoices.AddedLine) (bool, error) {
	for _, r := range m.rows {
		if r.LineItemID == l.LineItemID {
			return false, nil
		}
	}
	l.State = invoices.AddedLineWaiting
	m.rows = append(m.rows, l)
	return true, nil
}

func (m *memAdded) Waiting(_ context.Context, invoiceID string) ([]invoices.AddedLine, error) {
	var out []invoices.AddedLine
	for _, r := range m.rows {
		if r.InvoiceID == invoiceID && r.State == invoices.AddedLineWaiting {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memAdded) Settle(_ context.Context, ids []string, state invoices.AddedLineState, noteID *string) error {
	for i, r := range m.rows {
		for _, id := range ids {
			if r.LineItemID == id {
				m.rows[i].State, m.rows[i].CreditNoteID = state, noteID
			}
		}
	}
	return nil
}

func (m *memAdded) Release(_ context.Context, noteID string) ([]invoices.AddedLine, error) {
	var out []invoices.AddedLine
	for i, r := range m.rows {
		if r.CreditNoteID != nil && *r.CreditNoteID == noteID {
			m.rows[i].State, m.rows[i].CreditNoteID = invoices.AddedLineToInvoice, nil
			out = append(out, m.rows[i])
		}
	}
	return out, nil
}

type addedSetup struct {
	*refundSetup
	added *memAdded
}

func shippedOrder() *addedSetup { return &addedSetup{refundSetup: exampleOrder(), added: &memAdded{}} }

func (s *addedSetup) service(t *testing.T) *appinvoices.Service {
	return s.refundSetup.service(t).WithAddedLines(s.added)
}

// The order shipped and its invoice (32.70) was issued; packing was then
// finished: Product B (5.45) refunded and Product C (3.27) added for it.
// 2.18 goes back to the customer.
func (s *addedSetup) finishedAfterIssue(t *testing.T) *invoices.Invoice {
	t.Helper()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv, err := s.service(t).IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	r := s.afterIssue("r-1", "li-b", 1)
	last := len(s.refunds.list) - 1
	s.refunds.list[last].GoodsMinorUnits, s.refunds.list[last].AmountMinorUnits = r.AmountMinorUnits, 218
	s.addLine("li-c", 300, 27)
	return inv
}

func TestLineAddedAfterIssue_goesOnTheRefundsCreditNote(t *testing.T) {
	for _, lineFirst := range []bool{true, false} {
		s := shippedOrder()
		inv := s.finishedAfterIssue(t)
		svc := s.service(t)

		if lineFirst {
			require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))
			require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
		} else {
			require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
			require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))
		}
		require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"), "a replay")
		require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"), "a replay")

		assert.Equal(t, int64(3270), s.invoice(t).Totals().Gross, "the issued invoice never changes")
		notes := s.creditNotesOf(inv.ID)
		require.Len(t, notes, 1, "line first: %v", lineFirst)
		note := notes[0]
		assert.Equal(t, int64(-218), note.Totals().Gross, "line first: %v", lineFirst)
		require.Len(t, note.Lines, 2, "the refund and one added line")
		assert.Equal(t, int64(-1000), note.Lines[0].QuantityMilli)
		added := note.Lines[1]
		assert.Equal(t, "Product C", added.Description)
		assert.Equal(t, int64(1000), added.QuantityMilli)
		assert.Equal(t, int64(300), *added.NetMinor)
		assert.Equal(t, int64(27), *added.VATMinor, "its own VAT")
		assert.Equal(t, "sales_low", *added.VATCodeID)
		assert.Equal(t, invoices.AddedLineCredited, s.added.rows[0].State)
		credited := eventsOf(s.d.outbox, events.InvoiceAddedLinesCredited.Subject)
		require.Len(t, credited, 1)
		assert.Equal(t, note.ID, credited[0].Payload["entity_id"])
		assert.Empty(t, eventsOf(s.d.outbox, events.InvoiceLinesNotInvoiced.Subject))
	}
}

// Once the 2.18 is paid back and the credit note issued, the invoice is
// settled: 32.70 paid, 2.18 back, 2.18 credited.
func TestLineAddedAfterIssue_settledOnceTheRefundIsPaid(t *testing.T) {
	s := shippedOrder()
	inv := s.finishedAfterIssue(t)
	svc := s.service(t)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))
	_, err := svc.IssueByHand(shopCtx(), s.creditNotesOf(inv.ID)[0].ID)
	require.NoError(t, err)

	s.refunds.pay("r-1", today)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))

	got := s.invoice(t)
	assert.Equal(t, []int64{3270, -218}, paymentsOf(got))
	settled := got.Settlement(today)
	assert.Equal(t, int64(0), settled.Balance)
	assert.Equal(t, invoices.StatePaid, settled.State)
}

// The added items cost as much as the refund or more: a credit note
// cannot hold them. Nothing changes on any document; the shop is told.
func TestLineAddedAfterIssue_costingTheRefundOrMoreIsToBeInvoiced(t *testing.T) {
	for name, net := range map[string]int64{"the same": 500, "more": 1000} {
		t.Run(name, func(t *testing.T) {
			s := shippedOrder()
			inv := s.finishedAfterIssue(t)
			s.d.orders.lines[len(s.d.orders.lines)-1].TotalMinorUnits = net
			s.d.orders.lines[len(s.d.orders.lines)-1].TotalTaxMinorUnits = 45
			svc := s.service(t)
			require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
			require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))
			require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"), "a replay")

			note := s.creditNotesOf(inv.ID)[0]
			assert.Equal(t, int64(-545), note.Totals().Gross, "the refund's credit note as it was")
			assert.Equal(t, invoices.AddedLineToInvoice, s.added.rows[0].State)
			flagged := eventsOf(s.d.outbox, events.InvoiceLinesNotInvoiced.Subject)
			require.Len(t, flagged, 1, "told once")
			assert.Equal(t, inv.ID, flagged[0].Payload["entity_id"])
			assert.Equal(t, "order-1", flagged[0].Data()["sales_order_id"])
			assert.Equal(t, "exceeds_credit", flagged[0].Data()["reason"])
			assert.EqualValues(t, net+45, flagged[0].Data()["gross_minor_units"])
			assert.Equal(t, []any{"Product C"}, flagged[0].Data()["items"])
		})
	}
}

// No refund at all: the item is to be invoiced.
func TestLineAddedAfterIssue_withoutARefundIsToBeInvoiced(t *testing.T) {
	s := shippedOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	_, err = s.service(t).IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	s.addLine("li-c", 300, 27)

	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))

	assert.Equal(t, int64(3270), s.invoice(t).Totals().Gross)
	flagged := eventsOf(s.d.outbox, events.InvoiceLinesNotInvoiced.Subject)
	require.Len(t, flagged, 1)
	assert.Equal(t, "no_credit_note", flagged[0].Data()["reason"])
}

// A free item added after issue has nothing to invoice.
func TestLineAddedAfterIssue_aFreeItemIsLeftAlone(t *testing.T) {
	s := shippedOrder()
	s.finishedAfterIssue(t)
	s.addLine("li-free", 0, 0)

	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-free"))

	assert.Empty(t, s.added.rows)
}

// The shop typed the credit note's lines by hand: it is theirs.
func TestLineAddedAfterIssue_aCreditNoteEditedByHandIsLeftAlone(t *testing.T) {
	s := shippedOrder()
	inv := s.finishedAfterIssue(t)
	svc := s.service(t)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	note := s.savedWithLineIDs(s.creditNotesOf(inv.ID)[0].ID)
	in := draftInputOf(*note)
	in.Lines[0].Description = "Product B, damaged"
	_, err := svc.UpdateDraft(shopCtx(), note.ID, in)
	require.NoError(t, err)

	require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))

	assert.Len(t, s.creditNotesOf(inv.ID)[0].Lines, 1)
	flagged := eventsOf(s.d.outbox, events.InvoiceLinesNotInvoiced.Subject)
	require.Len(t, flagged, 1)
	assert.Equal(t, "credit_note_edited", flagged[0].Data()["reason"])
}

// Deleting the draft credit note lets go of the added items too: they are
// to be invoiced by hand.
func TestLineAddedAfterIssue_deletingTheCreditNoteLeavesThemToInvoice(t *testing.T) {
	s := shippedOrder()
	inv := s.finishedAfterIssue(t)
	svc := s.service(t)
	require.NoError(t, svc.RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, svc.OrderLineAdded(shopCtx(), "order-1", "li-c"))

	require.NoError(t, svc.DeleteDraft(shopCtx(), s.creditNotesOf(inv.ID)[0].ID))

	assert.Equal(t, invoices.AddedLineToInvoice, s.added.rows[0].State)
	flagged := eventsOf(s.d.outbox, events.InvoiceLinesNotInvoiced.Subject)
	require.Len(t, flagged, 1)
	assert.Equal(t, "credit_note_deleted", flagged[0].Data()["reason"])
}
