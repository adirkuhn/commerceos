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
// The order takes it, the event log names the change, and no stock moves.
func TestUpdateSalesOrder_changesTheOrdersLanguage(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) { o.Language = locale.Portuguese })}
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
	changes := eventsOf(t, outbox, subjectSalesOrderUpdated)
	require.Len(t, changes, 1)
	before, after := changeOf(t, changes[0], "language")
	assert.Equal(t, "pt-BR", before)
	assert.Equal(t, "nl", after)
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderStatusChanged))
}
