package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// The invoice payment an order's payment was recorded as is found by the
// order's id the payment keeps (external_refs), in both directions.
func TestPaymentsFromOrder_areThePaymentsRecordedFromTheOrder(t *testing.T) {
	d := newDeps()
	d.orders = stubOrders{order: oms.SalesOrder{ID: "order-1"}}
	inv := issuedInvoice(t, d)
	stored := d.repo.byID[inv.ID]
	stored.SalesOrderID = str("order-1")
	d.repo.byID[inv.ID] = stored
	refs := &payRefs{}
	svc := func() *appinvoices.Service { return d.service(t).WithPaymentRefs(refs) }
	_, err := svc().RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1000})
	require.NoError(t, err)
	got, err := svc().RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today.AddDate(0, 0, -5), AmountMinor: 2025,
		Source: &dedupe.Ref{Source: paydedupe.SourceOrder, ExternalID: "order-1"}})
	require.NoError(t, err)
	require.Len(t, got.Payments, 2)
	fromOrder := ""
	for _, p := range got.Payments {
		if p.AmountMinor == 2025 {
			fromOrder = p.ID
		}
	}

	found, pays, err := svc().PaymentsFromOrderInTx(shopCtx(), "order-1")
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, inv.ID, found.ID)
	require.Len(t, pays, 1, "the payment typed in is not the order's")
	assert.Equal(t, fromOrder, pays[0].ID)

	order, err := svc().OrderOfPaymentInTx(shopCtx(), fromOrder)
	require.NoError(t, err)
	assert.Equal(t, "order-1", order)
	order, err = svc().OrderOfPaymentInTx(shopCtx(), got.Payments[0].ID+got.Payments[1].ID)
	require.NoError(t, err)
	assert.Empty(t, order)

	_, _, err = svc().PaymentsFromOrderInTx(shopCtx(), "order-2")
	assert.ErrorIs(t, err, oms.ErrSalesOrderNotFound, "no order to lock")

	d.orders = stubOrders{order: oms.SalesOrder{ID: "order-3"}}
	none, pays, err := svc().PaymentsFromOrderInTx(shopCtx(), "order-3")
	require.NoError(t, err)
	assert.Nil(t, none, "an order without invoice")
	assert.Empty(t, pays)
}
