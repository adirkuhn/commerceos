package oms_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestGetSalesOrder_linesCarryTheBatchesTheirStockCameFrom(t *testing.T) {
	expiry := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	get := &stubGetSalesOrder{out: &appoms.GetSalesOrderResult{
		SalesOrder: omsDomain.SalesOrder{ID: "so-1"},
		LineItems:  []omsDomain.SalesOrderLineItem{{ID: "li-1", Quantity: 3}, {ID: "li-2", Quantity: 1}},
		Batches: map[string][]omsDomain.LineItemBatch{"li-1": {
			{LineItemID: "li-1", BatchID: "6f1f7f53-0c2b-4d0e-9a51-6d1c6a1c1a01", LotNumber: "L-1", ExpiryDate: &expiry, Quantity: 2},
			{LineItemID: "li-1", BatchID: "6f1f7f53-0c2b-4d0e-9a51-6d1c6a1c1a02", LotNumber: "L-2", Quantity: 1},
		}},
	}}
	w := doRequest(newTestRouter(&stubListSalesOrders{}, get, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{}, &stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{}), "GET", "/api/v1/sales-orders/so-1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Data struct {
			LineItems []map[string]any `json:"line_items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.LineItems, 2)
	batches, ok := body.Data.LineItems[0]["batches"].([]any)
	require.True(t, ok, "the first line lists its batches")
	require.Len(t, batches, 2)
	first := batches[0].(map[string]any)
	assert.Equal(t, "6f1f7f53-0c2b-4d0e-9a51-6d1c6a1c1a01", first["batch_id"])
	assert.Equal(t, "L-1", first["lot_number"])
	assert.Equal(t, "2027-01-31", first["expiry_date"])
	assert.EqualValues(t, 2, first["quantity"])
	second := batches[1].(map[string]any)
	assert.Nil(t, second["expiry_date"], "a batch without expiry says so")
	assert.Equal(t, []any{}, body.Data.LineItems[1]["batches"], "a line with no batch has an empty list")
}
