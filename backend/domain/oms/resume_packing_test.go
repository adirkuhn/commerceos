package oms

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// #337: an order the carrier scanned while its packing was still open
// with changes waiting keeps that packing; nothing new starts on it.
func TestCanResumePacking(t *testing.T) {
	woo := SalesOrderSourceWooCommerce
	cases := []struct {
		name    string
		order   SalesOrder
		source  SalesOrderSource
		waiting bool
		want    error
	}{
		{"processing, nothing waiting: as starting", SalesOrder{Status: SalesOrderStatusProcessing}, woo, false, nil},
		{"shipped with changes waiting", SalesOrder{Status: SalesOrderStatusShipped}, woo, true, nil},
		{"completed with changes waiting", SalesOrder{Status: SalesOrderStatusCompleted}, woo, true, nil},
		{"shipped, nothing waiting", SalesOrder{Status: SalesOrderStatusShipped}, woo, false, ErrOrderNotPackable},
		{"cancelled with changes waiting", SalesOrder{Status: SalesOrderStatusCancelled}, woo, true, ErrOrderNotPackable},
		{"packed already", SalesOrder{Status: SalesOrderStatusShipped, Packed: true}, woo, true, ErrOrderAlreadyPacked},
		{"a POS sale", SalesOrder{Status: SalesOrderStatusShipped}, SalesOrderSourcePOS, true, ErrPOSOrderNotFulfillable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.ErrorIs(t, c.order.CanResumePacking(c.source, c.waiting), c.want)
			if c.want == nil {
				assert.NoError(t, c.order.CanResumePacking(c.source, c.waiting))
			}
		})
	}
}

func TestHasLeft(t *testing.T) {
	assert.True(t, SalesOrderStatusShipped.HasLeft())
	assert.True(t, SalesOrderStatusCompleted.HasLeft())
	assert.False(t, SalesOrderStatusProcessing.HasLeft())
	assert.False(t, SalesOrderStatusCancelled.HasLeft())
	assert.Equal(t, []SalesOrderStatus{SalesOrderStatusShipped, SalesOrderStatusCompleted}, LeftStatuses())
}

func TestChangesWaiting(t *testing.T) {
	assert.False(t, ChangesWaiting(nil))
	assert.False(t, ChangesWaiting([]PackScan{{ActionType: PackScanActionPack}}))
	assert.True(t, ChangesWaiting([]PackScan{{ActionType: PackScanActionPack}, {ActionType: PackScanActionRefund}}))
	assert.True(t, ChangesWaiting([]PackScan{{ActionType: PackScanActionNewItem}}))
}
