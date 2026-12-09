package oms

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func paymentActivity(kind, invoiceID string) SalesOrderActivity {
	return SalesOrderActivity{ActivityType: kind, Metadata: PaymentActivityMetadata(invoiceID, "2026-0001")}
}

func TestLastPaidByInvoice(t *testing.T) {
	// newest first, as the repository lists them
	assert.True(t, LastPaidByInvoice([]SalesOrderActivity{
		{ActivityType: ActivityTypeMarkedPicked}, paymentActivity(ActivityTypePaidByInvoice, "inv-1"),
	}, "inv-1"), "other activity in between does not matter")
	assert.False(t, LastPaidByInvoice([]SalesOrderActivity{paymentActivity(ActivityTypePaidByInvoice, "inv-2")}, "inv-1"),
		"paid by another invoice")
	assert.False(t, LastPaidByInvoice([]SalesOrderActivity{
		paymentActivity(ActivityTypeMarkedPaid, ""), paymentActivity(ActivityTypePaidByInvoice, "inv-1"),
	}, "inv-1"), "marked paid by hand after the invoice reverted it")
	assert.False(t, LastPaidByInvoice([]SalesOrderActivity{
		paymentActivity(ActivityTypeUnpaidByInvoice, "inv-1"), paymentActivity(ActivityTypePaidByInvoice, "inv-1"),
	}, "inv-1"), "already reverted")
	assert.False(t, LastPaidByInvoice(nil, "inv-1"), "paid some other way")
}

func TestSalesOrder_CanRevertInvoicePayment(t *testing.T) {
	assert.True(t, SalesOrder{Status: SalesOrderStatusProcessing}.CanRevertInvoicePayment())
	assert.False(t, SalesOrder{Status: SalesOrderStatusProcessing, Packed: true}.CanRevertInvoicePayment())
	assert.False(t, SalesOrder{Status: SalesOrderStatusProcessing, Fulfilled: true}.CanRevertInvoicePayment())
	for _, s := range []SalesOrderStatus{SalesOrderStatusShipped, SalesOrderStatusCompleted, SalesOrderStatusCancelled, SalesOrderStatusAwaitingPayment} {
		assert.False(t, SalesOrder{Status: s}.CanRevertInvoicePayment(), s)
	}
}
