package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestOpenDelivery_TheOnlyDeliveryNoInvoiceNames(t *testing.T) {
	got := incoming.OpenDelivery([]incoming.Delivery{
		{ID: "march", InvoiceIDs: []string{"inv-1"}},
		{ID: "april"},
	})
	if assert.NotNil(t, got) {
		assert.Equal(t, "april", *got)
	}
}

func TestOpenDelivery_NoneWhenNotExactlyOne(t *testing.T) {
	assert.Nil(t, incoming.OpenDelivery(nil), "no deliveries yet")
	assert.Nil(t, incoming.OpenDelivery([]incoming.Delivery{{ID: "march"}, {ID: "april"}}), "two open: the user picks")
	assert.Nil(t, incoming.OpenDelivery([]incoming.Delivery{{ID: "march", InvoiceIDs: []string{"inv-1"}}}), "all invoiced")
}
