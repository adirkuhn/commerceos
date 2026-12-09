package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestOrderKeyOf(t *testing.T) {
	for ref, want := range map[string]string{
		"Order #1234":       "1234",
		"order 1234":        "1234",
		"ORDER#77":          "77",
		"POS-1700000000000": "POS-1700000000000",
		" WEB-12 ":          "WEB-12",
		"1234":              "1234",
	} {
		got, ok := invoices.OrderKeyOf(ref)
		assert.True(t, ok, ref)
		assert.Equal(t, want, got, ref)
	}
	for _, ref := range []string{"", "  ", "Refund order #1234", "refund 5"} {
		_, ok := invoices.OrderKeyOf(ref)
		assert.False(t, ok, ref)
	}
}

func TestOrderReferences_are_what_OrderKeyOf_reads_back(t *testing.T) {
	refs := invoices.OrderReferences("1234", "", "1234", "POS-9")
	assert.Equal(t, []string{"1234", "Order #1234", "Order 1234", "POS-9", "Order #POS-9", "Order POS-9"}, refs)
	for _, r := range refs {
		k, ok := invoices.OrderKeyOf(r)
		assert.True(t, ok, r)
		assert.Contains(t, []string{"1234", "POS-9"}, k, r)
	}
	assert.Empty(t, invoices.OrderReferences("", " "))
}
