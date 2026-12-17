package woocommerce

import (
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
