package oms_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// #337: the order names the packing it shipped from with changes waiting.
func TestGetSalesOrder_namesItsUnfinishedPacking(t *testing.T) {
	session := "6f1f7f53-0c2b-4d0e-9a51-6d1c6a1c1b01"
	for name, c := range map[string]struct {
		id   *string
		want any
	}{
		"shipped mid-packing": {&session, session},
		"nothing unfinished":  {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			get := &stubGetSalesOrder{out: &appoms.GetSalesOrderResult{
				SalesOrder: omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}, UnfinishedPackingID: c.id,
			}}
			w := doRequest(newTestRouter(&stubListSalesOrders{}, get, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{}, &stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{}), "GET", "/api/v1/sales-orders/so-1", nil)

			require.Equal(t, http.StatusOK, w.Code)
			var body struct {
				Data map[string]any `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, c.want, body.Data["unfinished_packing_id"])
		})
	}
}
