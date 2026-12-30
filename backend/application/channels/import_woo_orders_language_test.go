package channels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// #386: an order imported before is imported again with the language its
// customer chose for it in the shop since (cb_lang); a missing or unknown
// one, or the same, leaves the order's language as it is.
func TestImportWooOrders_aKnownOrderTakesTheLanguageItsCustomerChose(t *testing.T) {
	nl, english := locale.Dutch, locale.English
	for _, tc := range []struct {
		name string
		meta []integrationsDomain.WooMetaData
		want *locale.Locale
	}{
		{"chose Dutch", []integrationsDomain.WooMetaData{{Key: "cb_lang", Value: "nl"}}, &nl},
		{"chose English", []integrationsDomain.WooMetaData{{Key: "cb_lang", Value: "en"}}, &english},
		{"no language sent", nil, nil},
		{"an unknown language", []integrationsDomain.WooMetaData{{Key: "cb_lang", Value: "fr"}}, nil},
		{"the same language", []integrationsDomain.WooMetaData{{Key: "cb_lang", Value: "pt"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wo := simpleWooOrder()
			wo.MetaData = tc.meta
			h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
			customer := "customer-1"
			h.salesOrderRepo.byExternalID["501"] = omsDomain.SalesOrder{ID: "sales-order-1", Status: omsDomain.SalesOrderStatusProcessing,
				Language: locale.Portuguese, CustomerID: &customer}

			importOrders(t, h)

			if tc.want == nil {
				for _, call := range h.updateOrder.calls {
					assert.Nil(t, call.Language)
				}
				return
			}
			require.Len(t, h.updateOrder.calls, 1)
			require.NotNil(t, h.updateOrder.calls[0].Language)
			assert.Equal(t, *tc.want, *h.updateOrder.calls[0].Language)
			assert.Nil(t, h.updateOrder.calls[0].Status, "a language alone moves no stock")
		})
	}
}
