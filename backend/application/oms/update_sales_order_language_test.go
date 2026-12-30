package oms_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// #386: the customer chose another language for their order in the shop.
// The order takes it, its own event names the change (with the customer,
// who may follow it), and no stock moves.
func TestUpdateSalesOrder_changesTheOrdersLanguage(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		customer := "customer-1"
		o.Language, o.CustomerID = locale.Portuguese, &customer
	})}
	outbox := &stubOutboxRepo{}
	movements := &stubRecordMovement{}
	uc := appoms.NewUpdateSalesOrderUseCase(newMockGormDB(t), repo, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, movements, &stubReverseMovement{}, outbox)
	dutch := locale.Dutch

	updated, err := uc.Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{Language: &dutch})

	require.NoError(t, err)
	assert.Equal(t, locale.Dutch, updated.Language)
	assert.Equal(t, "nl", repo.gotUpdateFields["language"])
	assert.NotContains(t, repo.gotUpdateFields, "status")
	assert.Empty(t, movements.calls)
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderUpdated), "the language has its own event, never twice in the history")
	changed := eventsOf(t, outbox, "oms.sales_order.language_changed")
	require.Len(t, changed, 1)
	before, after := changeOf(t, changed[0], "language")
	assert.Equal(t, "pt-BR", before)
	assert.Equal(t, "nl", after)
	assert.Equal(t, "nl", changed[0]["data"].(map[string]any)["language"])
	assert.Equal(t, "customer-1", changed[0]["data"].(map[string]any)["customer_id"], "for the customer to follow")
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderStatusChanged))
}
