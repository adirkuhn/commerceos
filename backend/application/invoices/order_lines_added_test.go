package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// addLine adds an item to the order as packing does: a new line.
func (s *refundSetup) addLine(id string, net, vat int64) {
	s.d.orders.lines = append(s.d.orders.lines, oms.SalesOrderLineItem{ID: id, Name: "Product C", Quantity: 1,
		TotalMinorUnits: net, TotalTaxMinorUnits: vat, VATCodeID: str("sales_low"), AddedAfterCheckout: true})
	s.d.orders.order.TotalMinorUnits += net + vat // as AddSalesOrderLineItem bumps it
}

// #335 while the order is still packing: Product B (5.45) refunded and
// Product C (3.27) added. The draft invoices C, not B; 2.18 goes back,
// and the invoice is paid -- whichever event comes first.
func TestOrderLineAdded_theDraftTakesTheAddedItemNetOfTheRefund(t *testing.T) {
	for _, lineFirst := range []bool{true, false} {
		s := exampleOrder()
		draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
		require.NoError(t, err)
		r := s.refund("r-1", "li-b", 1)
		s.refunds.list[0].GoodsMinorUnits, s.refunds.list[0].AmountMinorUnits = r.AmountMinorUnits, 218
		s.addLine("li-c", 300, 27)

		if lineFirst {
			require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))
			require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
		} else {
			require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
			require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))
		}
		require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"), "a replay")

		got := s.invoice(t)
		assert.Equal(t, draft.ID, got.ID)
		assert.Equal(t, int64(3270-545+327), got.Totals().Gross, "line first: %v", lineFirst)

		inv, unsettled, err := s.service(t).IssueSettled(shopCtx(), got.ID)
		require.NoError(t, err)
		require.NoError(t, unsettled)
		s.refunds.pay("r-1", today)
		require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
		inv = s.invoice(t)
		assert.Equal(t, []int64{3270, -218}, paymentsOf(inv))
		assert.Equal(t, invoices.StatePaid, inv.Settlement(today).State, "the added item paid with the refund")
	}
}

func TestOrderLineAdded_anAddedItemWithoutRefundIsInvoiced(t *testing.T) {
	s := exampleOrder()
	_, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	s.addLine("li-c", 300, 27)

	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))

	assert.Equal(t, int64(3597), s.invoice(t).Totals().Gross)
	applied := eventsOf(s.d.outbox, events.InvoiceOrderLinesApplied.Subject)
	require.Len(t, applied, 1)
	assert.Equal(t, "li-c", applied[0].Data()["line_item_id"])
}

func TestOrderLineAdded_anIssuedOrEditedInvoiceOrNoneIsLeftAlone(t *testing.T) {
	s := exampleOrder()
	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"), "no invoice yet")

	_, inv := s.issuedByHandWith(t)
	s.addLine("li-c", 300, 27)
	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))
	assert.Equal(t, inv.Totals().Gross, s.invoice(t).Totals().Gross, "an issued invoice never changes")

	e := exampleOrder()
	draft, err := e.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	draft = e.savedWithLineIDs(draft.ID)
	in := draftInputOf(*draft)
	in.Lines[0].Description = "Product A, roasted"
	_, err = e.service(t).UpdateDraft(shopCtx(), draft.ID, in)
	require.NoError(t, err)
	e.addLine("li-c", 300, 27)
	require.NoError(t, e.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))
	assert.Equal(t, int64(3270), e.invoice(t).Totals().Gross, "the shop's own lines")
	assert.Empty(t, eventsOf(e.d.outbox, events.InvoiceOrderLinesApplied.Subject))
}

// The added items cost more than the refund: nothing went back, and the
// invoice stays open for the difference.
func TestOrderLineAdded_addedItemsCostingMoreLeaveTheDifferenceOpen(t *testing.T) {
	s := exampleOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	r := s.refund("r-1", "li-b", 1)
	s.refunds.list[0].GoodsMinorUnits, s.refunds.list[0].AmountMinorUnits = r.AmountMinorUnits, 0
	s.addLine("li-c", 1000, 90)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).OrderLineAdded(shopCtx(), "order-1", "li-c"))

	inv, unsettled, err := s.service(t).IssueSettled(shopCtx(), draft.ID)
	require.NoError(t, err)
	require.NoError(t, unsettled)
	assert.Equal(t, int64(3270-545+1090), inv.Totals().Gross)
	assert.Equal(t, []int64{3270}, paymentsOf(inv), "what was paid at checkout")
	assert.Equal(t, int64(1090-545), inv.Settlement(today).Balance, "still to pay")
}
