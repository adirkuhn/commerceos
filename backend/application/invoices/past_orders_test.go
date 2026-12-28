package invoices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/periods"
)

type fakePastOrders struct {
	orders []invoices.PastOrder
	got    invoices.PastOrderFilter
}

func (f *fakePastOrders) ListUninvoiced(_ context.Context, filter invoices.PastOrderFilter, limit int) ([]invoices.PastOrder, bool, error) {
	f.got = filter
	return f.orders, len(f.orders) > limit, nil
}

var pastRange = invoices.PastOrderFilter{From: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}

func pastService(t *testing.T, s *settleSetup) (*appinvoices.Service, *fakePastOrders) {
	l := &fakePastOrders{orders: []invoices.PastOrder{{SalesOrderID: "order-1", Number: "CO-1042", TotalMinorUnits: orderGross}}}
	return s.service(t).WithPastOrders(l), l
}

// #326: the preview says what a run would do, writing nothing.
func TestPreviewPastOrders(t *testing.T) {
	s := paidWebshopOrder()
	svc, l := pastService(t, s)

	p, err := svc.PreviewPastOrders(shopCtx(), pastRange)

	require.NoError(t, err)
	assert.Equal(t, pastRange, l.got)
	require.Len(t, p.Orders, 1)
	assert.NoError(t, p.Orders[0].Err, "ready")
	assert.Empty(t, s.d.repo.byID, "nothing written")
}

func TestPreviewPastOrders_tellsWhyAnOrderCannotBeDone(t *testing.T) {
	cases := map[string]struct {
		edit func(*settleSetup)
		why  error
	}{
		"no account":     {func(s *settleSetup) { delete(s.bookings, "woocommerce:revolut_cc") }, paymentmethods.ErrNoAccount},
		"amounts differ": {func(s *settleSetup) { s.d.orders.order.TotalMinorUnits = orderGross + 4 }, invoices.ErrOrderPaymentDiffers},
		"not paid":       {func(s *settleSetup) { s.d.orders.order.Status, s.d.orders.order.DatePaid = oms.SalesOrderStatusPending, nil }, invoices.ErrOrderNotPaid},
		"filed period": {func(s *settleSetup) {
			filed := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
			s.lock = periods.Lock{VATTo: &filed}
		}, invoices.ErrOrderInFiledPeriod},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := paidWebshopOrder()
			tc.edit(s)
			svc, _ := pastService(t, s)
			p, err := svc.PreviewPastOrders(shopCtx(), pastRange)
			require.NoError(t, err)
			require.Len(t, p.Orders, 1)
			assert.ErrorIs(t, p.Orders[0].Err, tc.why)
		})
	}
}

func TestPreviewPastOrders_needsARange(t *testing.T) {
	svc, _ := pastService(t, paidWebshopOrder())
	_, err := svc.PreviewPastOrders(shopCtx(), invoices.PastOrderFilter{})
	assert.ErrorIs(t, err, invoices.ErrPastOrdersRange)
}

// A run invoices, issues and records the checkout payment; run again it
// adds nothing, and one order failing does not stop the rest.
func TestInvoicePastOrders(t *testing.T) {
	s := paidWebshopOrder()
	svc, _ := pastService(t, s)

	out, err := svc.InvoicePastOrders(shopCtx(), []string{"order-gone", "order-1"}, false)

	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Error(t, out[0].Err, "an order that is gone is told")
	require.NoError(t, out[1].Err)
	require.NotEmpty(t, out[1].InvoiceID)
	inv, err := svc.Get(shopCtx(), out[1].InvoiceID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, inv.Status)
	require.Len(t, inv.Payments, 1)
	assert.Equal(t, int64(orderGross), inv.Payments[0].AmountMinor)
	assert.Equal(t, "ledger-1003020", *inv.Payments[0].LedgerAccountID)

	again, err := svc.InvoicePastOrders(shopCtx(), []string{"order-1"}, false)
	require.NoError(t, err)
	assert.ErrorIs(t, again[0].Err, invoices.ErrOrderAlreadyInvoiced)
	assert.Len(t, s.d.repo.byID, 1, "never a second invoice")
}

// An order in a filed VAT period is invoiced only when the shop says so,
// and one that cannot be paid is never invoiced.
func TestInvoicePastOrders_filedPeriodByChoiceOnly(t *testing.T) {
	s := paidWebshopOrder()
	filed := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	s.lock = periods.Lock{VATTo: &filed}
	svc, _ := pastService(t, s)

	out, err := svc.InvoicePastOrders(shopCtx(), []string{"order-1"}, false)
	require.NoError(t, err)
	assert.ErrorIs(t, out[0].Err, invoices.ErrOrderInFiledPeriod)
	assert.Empty(t, s.d.repo.byID)

	out, err = svc.InvoicePastOrders(shopCtx(), []string{"order-1"}, true)
	require.NoError(t, err)
	require.NoError(t, out[0].Err)
	assert.Len(t, s.d.repo.byID, 1)
}

func TestInvoicePastOrders_notPaidIsNotInvoiced(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "cod"
	svc, _ := pastService(t, s)

	out, err := svc.InvoicePastOrders(shopCtx(), []string{"order-1"}, true)
	require.NoError(t, err)
	assert.ErrorIs(t, out[0].Err, invoices.ErrOrderNotPaid)
	assert.Empty(t, s.d.repo.byID)
}

func TestInvoicePastOrders_size(t *testing.T) {
	svc, _ := pastService(t, paidWebshopOrder())
	_, err := svc.InvoicePastOrders(shopCtx(), nil, false)
	assert.ErrorIs(t, err, invoices.ErrBulkEmpty)
	_, err = svc.InvoicePastOrders(shopCtx(), make([]string, invoices.MaxPastOrders+1), false)
	assert.ErrorIs(t, err, invoices.ErrBulkTooMany)
}

// A failure on one order is told with it, as INTERNAL, and the run goes on.
func TestInvoicePastOrders_aFailureIsToldAndTheRunGoesOn(t *testing.T) {
	s := paidWebshopOrder()
	s.d.repo.err = errors.New("db down")
	svc, _ := pastService(t, s)

	out, err := svc.InvoicePastOrders(shopCtx(), []string{"order-1", "order-gone"}, false)

	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.ErrorContains(t, out[0].Err, "db down")
	assert.ErrorIs(t, out[1].Err, oms.ErrSalesOrderNotFound)

	p, err := svc.PreviewPastOrders(shopCtx(), pastRange)
	require.NoError(t, err, "the preview writes nothing, so it does not fail")
	assert.NoError(t, p.Orders[0].Err)
}
