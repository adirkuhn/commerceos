package oms_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestSetOrderLayout(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) { o.Status = omsDomain.SalesOrderStatusCompleted })}
	outbox := &eventrecordtest.Outbox{}
	layout := "l-2"

	err := appoms.NewSetOrderLayoutUseCase(newMockGormDB(t), repo, outbox).Execute(context.Background(), "sales-order-1", &layout)

	require.NoError(t, err)
	assert.Equal(t, &layout, repo.gotUpdateFields["layout_id"])
	assert.Len(t, repo.gotUpdateFields, 2, "only the layout and the time it changed")
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "oms.sales_order.layout_changed", e.Subject)
}
