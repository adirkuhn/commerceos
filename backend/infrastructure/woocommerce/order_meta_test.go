package woocommerce

import (
	"encoding/json"
	"testing"

	wc "github.com/adirkuhn/go-woocommerce-api"
	"github.com/stretchr/testify/assert"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func TestToWooOrder_carriesTheOrdersStringMeta(t *testing.T) {
	result := toWooOrder(wc.Order{ID: 27600, MetaData: []wc.MetaData{
		{Key: "_billing_vat_number", Value: "XX000000001"},
		{Key: "_eu_vat_evidence", Value: map[string]any{"exemption": map[string]any{"vat_number": "XX000000002"}}},
		{Key: "is_vat_exempt", Value: "yes"},
	}})

	assert.Equal(t, []integrationsDomain.WooMetaData{
		{Key: "_billing_vat_number", Value: "XX000000001"},
		{Key: "is_vat_exempt", Value: "yes"},
	}, result.MetaData, "a structured value is left out")
}

func TestToWooOrder_carriesEachLinesIDAndTaxRates(t *testing.T) {
	var o wc.Order
	err := json.Unmarshal([]byte(`{"id": 1234, "line_items": [
		{"id": 11, "name": "Product B", "quantity": 1, "total": "4.50", "total_tax": "0.95",
		 "taxes": [{"id": 3, "total": "0.95", "subtotal": "0.95"}]},
		{"id": 12, "name": "Gift card", "quantity": 1, "total": "10.00", "total_tax": "0.00", "taxes": []}
	]}`), &o)
	assert.NoError(t, err)

	result := toWooOrder(o)

	assert.Equal(t, 11, result.LineItems[0].ID)
	assert.Equal(t, []int{3}, result.LineItems[0].TaxRateIDs)
	assert.Equal(t, 12, result.LineItems[1].ID)
	assert.Empty(t, result.LineItems[1].TaxRateIDs)
}
