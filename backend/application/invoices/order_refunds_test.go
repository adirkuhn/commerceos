package invoices_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// An order's refunds on its invoice (#295, part 1).

// memRefunds keeps an order's refunds in memory and links them as the
// repository does: a payment of the refund's own invoice, one refund each.
type memRefunds struct {
	list []oms.SalesOrderRefund
	inv  *memInvoices
}

func (m *memRefunds) ListBySalesOrder(_ context.Context, id string) (oms.SalesOrderRefunds, error) {
	var out oms.SalesOrderRefunds
	for _, r := range m.list {
		if r.SalesOrderID == id {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRefunds) FindByID(_ context.Context, id string) (*oms.SalesOrderRefund, error) {
	for _, r := range m.list {
		if r.ID == id {
			return &r, nil
		}
	}
	return nil, oms.ErrSalesOrderRefundNotFound
}

func (m *memRefunds) LinkInvoice(_ context.Context, orderID, invoiceID string) ([]string, error) {
	var ids []string
	for i, r := range m.list {
		if r.SalesOrderID == orderID && r.InvoiceID == nil {
			m.list[i].InvoiceID = str(invoiceID)
			ids = append(ids, r.ID)
		}
	}
	return ids, nil
}

func (m *memRefunds) LinkPayment(_ context.Context, refundID, paymentID string) (bool, error) {
	for _, r := range m.list {
		if r.ID != refundID && r.InvoicePaymentID != nil && *r.InvoicePaymentID == paymentID {
			return false, oms.ErrRefundPaymentLinked
		}
	}
	for i, r := range m.list {
		if r.ID != refundID || r.InvoicePaymentID != nil || r.InvoiceID == nil {
			continue
		}
		for _, p := range m.inv.payments[*r.InvoiceID] {
			if p.ID == paymentID {
				m.list[i].InvoicePaymentID = str(paymentID)
				return true, nil
			}
		}
	}
	return false, nil
}

func (m *memRefunds) UnlinkPayment(_ context.Context, paymentID string) (string, error) {
	for i, r := range m.list {
		if r.InvoicePaymentID != nil && *r.InvoicePaymentID == paymentID {
			m.list[i].InvoicePaymentID = nil
			return r.ID, nil
		}
	}
	return "", nil
}

func (m *memRefunds) pay(id string, on time.Time) {
	for i := range m.list {
		if m.list[i].ID == id {
			m.list[i].MarkPaid(oms.RefundPayment{PaidOn: on})
		}
	}
}

// refundSetup is the issue's example: 2 × Product A and 1 × Product B at
// 9%, prices without VAT, shipping 5.00; paid online, 32.70.
type refundSetup struct {
	*settleSetup
	refunds *memRefunds
	refs    *payRefs
}

func exampleOrder() *refundSetup {
	s := paidWebshopOrder()
	s.d.orders.order.TotalMinorUnits = 3270
	s.d.orders.order.TaxTotalMinorUnits = 270
	s.d.orders.lines = []oms.SalesOrderLineItem{
		{ID: "li-a", Name: "Product A", Quantity: 2, TotalMinorUnits: 2000, TotalTaxMinorUnits: 180, VATCodeID: str("sales_low")},
		{ID: "li-b", Name: "Product B", Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45, VATCodeID: str("sales_low")},
		{ID: "li-s", Kind: oms.LineKindShipping, Quantity: 1, TotalMinorUnits: 500, TotalTaxMinorUnits: 45, VATCodeID: str("sales_low")},
	}
	return &refundSetup{settleSetup: s, refunds: &memRefunds{inv: s.d.repo}, refs: &payRefs{}}
}

// refund refunds quantity units of the line, as packing does: the line's
// refunded totals and a refund row.
func (s *refundSetup) refund(id, lineID string, quantity int64) oms.SalesOrderRefund {
	var r oms.SalesOrderRefund
	for i, li := range s.d.orders.lines {
		if li.ID != lineID {
			continue
		}
		amount := li.RefundAmount(quantity)
		s.d.orders.lines[i].RefundedQuantity += quantity
		s.d.orders.lines[i].RefundedAmountMinorUnits += amount
		r = oms.SalesOrderRefund{ID: id, SalesOrderID: "order-1", LineItemID: str(lineID), ItemName: li.Name, Quantity: quantity,
			AmountMinorUnits: amount, CurrencyCode: "EUR", State: oms.RefundStateOpen}
	}
	s.refunds.list = append(s.refunds.list, r)
	return r
}

func (s *refundSetup) service(t *testing.T) *appinvoices.Service {
	return s.settleSetup.service(t).WithOrderRefunds(s.refunds).WithRefundCredits(s.refunds).WithPaymentRefs(s.refs)
}

func (s *refundSetup) invoice(t *testing.T) *invoices.Invoice {
	t.Helper()
	inv, err := s.service(t).FindBySalesOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	return inv
}

func paymentsOf(inv *invoices.Invoice) []int64 {
	var out []int64
	for _, p := range inv.Payments {
		out = append(out, p.AmountMinor)
	}
	return out
}

func TestFromOrder_leavesOutWhatWasRefundedBefore(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)

	inv, err := s.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	require.Len(t, inv.Lines, 2, "Product B is left out")
	assert.Equal(t, "Product A", inv.Lines[0].Description)
	assert.Equal(t, "Shipping", inv.Lines[1].Description, "the shipping line, worded in the invoice's language")
	totals := inv.Totals()
	assert.Equal(t, int64(2725), totals.Gross)
	assert.Equal(t, int64(2500), totals.Net)
	assert.Equal(t, int64(225), totals.VAT)
	require.NotNil(t, s.refunds.list[0].InvoiceID, "the refund is recorded on it")
	assert.Equal(t, inv.ID, *s.refunds.list[0].InvoiceID)
	linked := eventsOf(s.d.outbox, events.SalesOrderRefundLinked.Subject)
	require.Len(t, linked, 1)
	assert.Equal(t, [2]any{nil, inv.ID}, linked[0].Changes()["invoice_id"])
}

// 1 of 3 units refunded for an amount that does not divide evenly: the
// invoice is the order's total less the refund, to the cent.
func TestFromOrder_partOfALineToTheCent(t *testing.T) {
	s := exampleOrder()
	s.d.orders.lines[0] = oms.SalesOrderLineItem{ID: "li-a", Name: "Product A", Quantity: 3, TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: str("sales_low")}
	s.d.orders.order.TotalMinorUnits = 1090 + 545 + 545
	r := s.refund("r-1", "li-a", 1)
	require.Equal(t, int64(363), r.AmountMinorUnits, "10.90 / 3")

	inv, err := s.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, s.d.orders.order.TotalMinorUnits-363, inv.Totals().Gross)
	assert.Equal(t, int64(2000), inv.Lines[0].QuantityMilli, "the units left")
}

func TestFromOrder_anOrderRefundedInFullGetsNoInvoice(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-a", 2)
	s.refund("r-2", "li-b", 1)

	_, err := s.service(t).FromOrder(shopCtx(), "order-1")

	assert.ErrorIs(t, err, invoices.ErrOrderFullyRefunded)
	assert.Empty(t, s.d.repo.byID)
}

// The order rule's path: issued and settled, the customer's whole payment
// is recorded; the refund is due until it is paid back, then balance 0.
func TestIssueSettled_aRefundedOrderIsSettledThenPaidBack(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	inv, unsettled, err := s.service(t).IssueSettled(shopCtx(), draft.ID)

	require.NoError(t, err)
	require.NoError(t, unsettled)
	assert.Equal(t, []int64{3270}, paymentsOf(inv), "what the customer paid, in full")
	st := inv.Settlement(today)
	assert.Equal(t, int64(-545), st.Balance)
	assert.Equal(t, invoices.StateRefundDue, st.State)
	assert.Equal(t, appinvoices.OrderPaymentRecorded, orderPayment(t, s.service(t), inv.ID).State)

	s.refunds.pay("r-1", today)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"), "a replay")

	inv = s.invoice(t)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(inv), "one payment back")
	assert.Equal(t, int64(0), inv.Settlement(today).Balance)
	assert.Equal(t, invoices.StatePaid, inv.Settlement(today).State)
	back := inv.Payments[1]
	assert.Equal(t, "Refund Product B, order CO-1042", back.Note)
	require.NotNil(t, back.LedgerAccountID, "on the account the order's payment method books on")
	assert.Equal(t, "ledger-1003020", *back.LedgerAccountID)
	require.NotNil(t, s.refunds.list[0].InvoicePaymentID)
	assert.Equal(t, back.ID, *s.refunds.list[0].InvoicePaymentID)
}

// Paid back before the invoice was issued: issuing records both.
func TestIssueByHand_aRefundPaidBackBeforeIsRecordedWithThePayment(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today.AddDate(0, 0, -2))
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	inv, err := s.service(t).IssueByHand(shopCtx(), draft.ID)

	require.NoError(t, err)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(inv))
	assert.Equal(t, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), inv.Payments[1].PaidOn, "the day it was paid back")
	assert.Equal(t, int64(0), inv.Settlement(today).Balance)
	assert.Equal(t, inv.Payments[1].ID, *s.refunds.list[0].InvoicePaymentID)
	assert.Equal(t, "Paid "+inv.Number, inv.PaymentText)
}

// A refund's negative payment alone is not the order's payment.
func TestOrderPayment_aRefundAloneIsNotTheOrdersPayment(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)
	s.bookings = fakeBookings{} // the method has no account: issued without its payment
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv, err := s.service(t).IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{-545}, paymentsOf(inv))

	assert.Equal(t, appinvoices.OrderPaymentNoAccount, orderPayment(t, s.service(t), inv.ID).State)
	revolut := "ledger-1003020"
	s.bookings = fakeBookings{"woocommerce:revolut_cc": {AccountID: "fa-revolut", LedgerAccountID: &revolut}}
	settled, err := s.service(t).SettleFromOrder(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, []int64{-545, 3270}, paymentsOf(settled))
	assert.Equal(t, int64(0), settled.Settlement(today).Balance)
}

// A bank or payout import that recorded the money paid back already is
// linked, not recorded a second time.
func TestRefundChanged_linksThePaymentAnImportRecordedAlready(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	_, _, err = s.service(t).IssueSettled(shopCtx(), draft.ID)
	require.NoError(t, err)
	bankTx := "bank-tx-1"
	inv := s.invoice(t)
	imported := invoices.Payment{InvoiceID: inv.ID, PaidOn: today.AddDate(0, 0, -1), AmountMinor: -545, BankTransactionID: &bankTx}
	require.NoError(t, s.service(t).AddPaymentInTx(shopCtx(), &imported))

	s.refunds.pay("r-1", today)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	inv = s.invoice(t)
	assert.Equal(t, []int64{3270, -545}, paymentsOf(inv), "not a second payment")
	assert.Equal(t, imported.ID, *s.refunds.list[0].InvoicePaymentID)
}

// Two refunds of one amount each link a payment of their own.
func TestRefundChanged_equalRefundsEachTheirOwnPayment(t *testing.T) {
	s := exampleOrder()
	s.d.orders.lines[1].Quantity, s.d.orders.lines[1].TotalMinorUnits, s.d.orders.lines[1].TotalTaxMinorUnits = 2, 1000, 90
	s.d.orders.order.TotalMinorUnits = 3270 + 545
	s.refund("r-1", "li-b", 1)
	s.refund("r-2", "li-b", 1)
	s.refunds.pay("r-1", today)
	s.refunds.pay("r-2", today)
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	inv, err := s.service(t).IssueByHand(shopCtx(), draft.ID)

	require.NoError(t, err)
	assert.Equal(t, []int64{3815, -545, -545}, paymentsOf(inv))
	assert.Equal(t, int64(0), inv.Settlement(today).Balance)
	require.NotNil(t, s.refunds.list[0].InvoicePaymentID)
	require.NotNil(t, s.refunds.list[1].InvoicePaymentID)
	assert.NotEqual(t, *s.refunds.list[0].InvoicePaymentID, *s.refunds.list[1].InvoicePaymentID)
}

// Removing the negative payment unlinks it: the refund stays paid, open
// for a payment again, and is not recorded again by itself.
func TestDeletePayment_unlinksTheRefund(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv, err := s.service(t).IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	back := inv.Payments[1].ID

	_, err = s.service(t).DeletePayment(shopCtx(), inv.ID, back)

	require.NoError(t, err)
	assert.Nil(t, s.refunds.list[0].InvoicePaymentID)
	assert.Equal(t, oms.RefundStatePaid, s.refunds.list[0].State)
	unlinked := eventsOf(s.d.outbox, events.SalesOrderRefundUnlinked.Subject)
	require.Len(t, unlinked, 1)
	assert.Equal(t, "r-1", unlinked[0].Payload["entity_id"])
	assert.Equal(t, [2]any{back, nil}, unlinked[0].Changes()["invoice_payment_id"])

	s.refund("r-2", "li-a", 1)
	s.refunds.list[1].InvoiceID = str(inv.ID)
	s.refunds.pay("r-2", today)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-2"))
	assert.Equal(t, []int64{3270, -1090}, paymentsOf(s.invoice(t)), "only the refund paid back now")
}

// A draft follows a refund recorded after it was made.
func TestRefundChanged_aDraftTakesTheRefundOffItsLines(t *testing.T) {
	s := exampleOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	require.Equal(t, int64(3270), draft.Totals().Gross)

	s.refund("r-1", "li-b", 1)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"), "a replay")

	got := s.invoice(t)
	assert.Equal(t, draft.ID, got.ID)
	assert.Equal(t, int64(2725), got.Totals().Gross)
	assert.Len(t, got.Lines, 2)
	assert.False(t, got.RefundReview)
	assert.Equal(t, draft.ID, *s.refunds.list[0].InvoiceID)
	applied := eventsOf(s.d.outbox, events.InvoiceRefundApplied.Subject)
	require.Len(t, applied, 1, "once")
	assert.Equal(t, [2]any{float64(3270), float64(2725)}, applied[0].Changes()["gross_minor_units"])
	assert.Equal(t, "r-1", applied[0].Data()["refund_id"])
}

// A draft the shop edited keeps its lines: it is marked for review.
func TestRefundChanged_anEditedDraftIsMarkedForReview(t *testing.T) {
	s := exampleOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	draft = s.savedWithLineIDs(draft.ID)
	in := draftInputOf(*draft)
	in.Lines[0].Description = "Product A, roasted"
	edited, err := s.service(t).UpdateDraft(shopCtx(), draft.ID, in)
	require.NoError(t, err)
	require.True(t, edited.LinesEdited)

	s.refund("r-1", "li-b", 1)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	got := s.invoice(t)
	assert.Equal(t, int64(3270), got.Totals().Gross, "its lines as typed")
	assert.True(t, got.RefundReview)
	assert.Nil(t, s.refunds.list[0].InvoiceID, "not recorded on it")
	assert.Len(t, eventsOf(s.d.outbox, events.InvoiceRefundReviewFlagged.Subject), 1)

	// Saving its lines again after the notice clears it.
	in = draftInputOf(*got)
	in.Lines = in.Lines[:2]
	again, err := s.service(t).UpdateDraft(shopCtx(), draft.ID, in)
	require.NoError(t, err)
	assert.False(t, again.RefundReview)
}

func TestUpdateDraft_savedAsItWasIsNoEdit(t *testing.T) {
	s := exampleOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	draft = s.savedWithLineIDs(draft.ID)
	in := draftInputOf(*draft)
	in.Reference = "PO-1"
	got, err := s.service(t).UpdateDraft(shopCtx(), draft.ID, in)
	require.NoError(t, err)
	assert.False(t, got.LinesEdited, "only its notes changed")
}

func TestRefundChanged_aDraftOfAnOrderRefundedInFullIsDeleted(t *testing.T) {
	s := exampleOrder()
	draft, err := s.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	s.refund("r-1", "li-a", 2)
	s.refund("r-2", "li-b", 1)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-2"))

	_, err = s.service(t).Get(shopCtx(), draft.ID)
	assert.ErrorIs(t, err, invoices.ErrNotFound)
	deleted := eventsOf(s.d.outbox, events.InvoiceDeleted.Subject)
	require.Len(t, deleted, 1)
	assert.Equal(t, "order_refunded", deleted[0].Data()["reason"])
}

// Issued before the refund, the invoice is the credit note's: it does not
// change, and no payment goes on it.
func TestRefundChanged_anInvoiceIssuedBeforeTheRefundStaysAsIssued(t *testing.T) {
	s := exampleOrder()
	_, inv := s.issuedByHandWith(t)
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)

	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	got := s.invoice(t)
	assert.Equal(t, inv.Totals().Gross, got.Totals().Gross)
	assert.Equal(t, []int64{3270}, paymentsOf(got))
	assert.Nil(t, s.refunds.list[0].InvoicePaymentID)
}

func TestRefundChanged_noInvoiceOrNoRefundIsNothing(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "gone"))
	assert.Empty(t, s.d.repo.byID)
}

// Orders without refunds give the same invoices and payments as before.
func TestOrdersWithoutRefunds_sameInvoiceAndPaymentAsBefore(t *testing.T) {
	plain := paidWebshopOrder()
	_, before := plain.issuedByHand(t)

	s := &refundSetup{settleSetup: paidWebshopOrder()}
	s.refunds, s.refs = &memRefunds{inv: s.d.repo}, &payRefs{}
	_, after := s.issuedByHandWith(t)

	assert.Equal(t, lineViews(before.Lines), lineViews(after.Lines))
	assert.Equal(t, before.Totals(), after.Totals())
	assert.Equal(t, paymentsOf(before), paymentsOf(after))
	assert.Equal(t, []int64{orderGross}, paymentsOf(after))
	assert.Equal(t, before.Payments[0].Note, after.Payments[0].Note)
	assert.Equal(t, before.Settlement(today), after.Settlement(today))
	assert.Empty(t, eventsOf(s.d.outbox, events.SalesOrderRefundLinked.Subject))
}

// The order origin is the webshop in every refund test.
var _ = integrationsDomain.OriginWooCommerce

func (s *refundSetup) issuedByHandWith(t *testing.T) (*appinvoices.Service, *invoices.Invoice) {
	t.Helper()
	svc := s.service(t)
	draft, err := svc.FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv, err := svc.IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	return svc, inv
}

func lineViews(lines []invoices.Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = fmt.Sprintf("%s|%d|%d|%v|%v", l.Description, l.QuantityMilli, l.UnitPriceMinor, deref(l.NetMinor), deref(l.VATMinor))
	}
	return out
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// savedWithLineIDs gives the stored draft's lines the ids a database
// would, as the editor sends them back.
func (s *refundSetup) savedWithLineIDs(id string) *invoices.Invoice {
	inv := s.d.repo.byID[id]
	for i := range inv.Lines {
		inv.Lines[i].ID = fmt.Sprintf("line-%d", i)
	}
	s.d.repo.byID[id] = inv
	return &inv
}

// eventsOf are the recorded events of subject.
func eventsOf(o *eventrecordtest.Outbox, subject string) []eventrecordtest.Event {
	var out []eventrecordtest.Event
	for _, e := range o.Events {
		if e.Subject == subject {
			out = append(out, e)
		}
	}
	return out
}

// The repair does not list an invoice made net of the order's refunds.
func TestOrderTotalRepair_aNetInvoiceIsNotListed(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	_, inv := s.issuedByHandWith(t)
	require.Equal(t, int64(2725), inv.Totals().Gross)
	store := &repairStore{d: s.d, booked: map[string]time.Time{}}

	got, err := s.service(t).WithOrderRepair(appinvoices.OrderRepair{Store: store, Bookings: store, Locks: fakeLocks(periods.Lock{})}).
		OrderTotalRepair(shopCtx())

	require.NoError(t, err)
	assert.Equal(t, 1, got.Checked)
	assert.Empty(t, got.Cases)
}

// Paid back on a day of a filed VAT period: the payment goes on the
// invoice's issue date, as the order's payment does.
func TestRefundChanged_aRefundPaidInALockedPeriodGoesOnTheIssueDate(t *testing.T) {
	s := exampleOrder()
	filed := today.AddDate(0, 0, -3)
	s.lock = periods.Lock{VATTo: &filed}
	s.refund("r-1", "li-a", 2)
	_, inv := s.issuedByHandWith(t)

	s.refunds.pay("r-1", today.AddDate(0, 0, -5))
	require.NoError(t, s.service(t).RefundChanged(shopCtx(), "r-1"))

	inv = s.invoice(t)
	require.Len(t, inv.Payments, 2)
	back := inv.Payments[1]
	assert.Equal(t, *inv.IssueDate, back.PaidOn, "not in the filed period")
	assert.Equal(t, "Refund 2 × Product A, order CO-1042", back.Note)
	assert.Equal(t, int64(-2180), back.AmountMinor)
}

// A payment method that books on no account yet: the payment back waits
// for its bank transaction, as any payment without one.
func TestRefundChanged_aMethodWithoutAnAccountRecordsThePaymentWithoutOne(t *testing.T) {
	s := exampleOrder()
	s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{Name: "Revolut"}
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)
	_, inv := s.issuedByHandWith(t)

	require.Equal(t, []int64{-545}, paymentsOf(inv), "the order's payment waits for its bank transaction; the refund was marked paid")
	assert.Nil(t, inv.Payments[0].LedgerAccountID)
}

// failingRefunds fails where told to.
type failingRefunds struct {
	*memRefunds
	find, unlink error
}

func (f failingRefunds) FindByID(ctx context.Context, id string) (*oms.SalesOrderRefund, error) {
	if f.find != nil {
		return nil, f.find
	}
	return f.memRefunds.FindByID(ctx, id)
}

func (f failingRefunds) UnlinkPayment(ctx context.Context, id string) (string, error) {
	if f.unlink != nil {
		return "", f.unlink
	}
	return f.memRefunds.UnlinkPayment(ctx, id)
}

func TestRefundChanged_aFailingReadIsReported(t *testing.T) {
	s := exampleOrder()
	boom := errors.New("boom")
	svc := s.settleSetup.service(t).WithOrderRefunds(failingRefunds{memRefunds: s.refunds, find: boom})

	assert.ErrorIs(t, svc.RefundChanged(shopCtx(), "r-1"), boom)
	assert.NoError(t, s.settleSetup.service(t).RefundChanged(shopCtx(), "r-1"), "without refunds wired it is nothing")
}

func TestDeletePayment_aFailingUnlinkKeepsThePayment(t *testing.T) {
	s := exampleOrder()
	s.refund("r-1", "li-b", 1)
	s.refunds.pay("r-1", today)
	_, inv := s.issuedByHandWith(t)
	boom := errors.New("boom")
	svc := s.settleSetup.service(t).WithOrderRefunds(failingRefunds{memRefunds: s.refunds, unlink: boom}).WithPaymentRefs(s.refs)

	_, err := svc.DeletePayment(shopCtx(), inv.ID, inv.Payments[1].ID)

	assert.ErrorIs(t, err, boom)
	assert.Len(t, s.invoice(t).Payments, 2)
}
