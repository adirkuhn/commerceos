package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func newUpdateUC(t *testing.T, repo *stubSalesOrderRepo) *appoms.UpdateSalesOrderUseCase {
	return appoms.NewUpdateSalesOrderUseCase(newMockGormDB(t), repo, &stubOrigins{}, &stubSalesOrderLineItemRepo{}, &stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &stubReverseMovement{}, &stubOutboxRepo{})
}

func TestUpdateSalesOrder_booksALocalDelivery(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(nil)}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	delivery := &omsDomain.LocalDelivery{Date: day, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed}

	updated, err := newUpdateUC(t, repo).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		LocalDelivery: &appoms.LocalDeliveryUpdate{Delivery: delivery},
	})

	require.NoError(t, err)
	assert.Equal(t, &day, repo.gotUpdateFields["delivery_date"])
	assert.Equal(t, "09:00", repo.gotUpdateFields["delivery_slot_start"])
	assert.Equal(t, "22:00", repo.gotUpdateFields["delivery_slot_end"])
	assert.Equal(t, &confirmed, repo.gotUpdateFields["delivery_presence_confirmed_at"])
	assert.Equal(t, &day, repo.gotUpdateFields["ship_by_date"], "the delivery day is when it must leave")
	assert.Equal(t, delivery, updated.LocalDelivery)
}

func TestUpdateSalesOrder_clearsALocalDelivery(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: day})
	})}

	updated, err := newUpdateUC(t, repo).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		LocalDelivery: &appoms.LocalDeliveryUpdate{Delivery: nil},
	})

	require.NoError(t, err)
	assert.Contains(t, repo.gotUpdateFields, "delivery_date")
	assert.Nil(t, repo.gotUpdateFields["delivery_date"])
	assert.Nil(t, repo.gotUpdateFields["ship_by_date"])
	assert.Nil(t, updated.LocalDelivery)
}

func TestUpdateSalesOrder_noLocalDeliveryUpdateLeavesItAlone(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(nil)}
	note := "ring twice"

	_, err := newUpdateUC(t, repo).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{CustomerNote: &note})

	require.NoError(t, err)
	assert.NotContains(t, repo.gotUpdateFields, "delivery_date")
	assert.NotContains(t, repo.gotUpdateFields, "ship_by_date")
}
