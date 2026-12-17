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

const (
	subjectSalesOrderUpdated          = "oms.sales_order.updated"
	subjectSalesOrderDeliveryRebooked = "oms.sales_order.delivery_rebooked"
	subjectSalesOrderStatusChanged    = "oms.sales_order.status_changed"
)

func updateUCWithOutbox(t *testing.T, repo *stubSalesOrderRepo, outbox *stubOutboxRepo, origins *stubOrigins) *appoms.UpdateSalesOrderUseCase {
	return appoms.NewUpdateSalesOrderUseCase(newMockGormDB(t), repo, origins, &stubSalesOrderLineItemRepo{}, &stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &stubReverseMovement{}, outbox)
}

// eventsOf decodes every event with subject the stub recorded.
func eventsOf(t *testing.T, o *stubOutboxRepo, subject string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for i, s := range o.calls {
		if s == subject {
			out = append(out, decodePayload(t, o.payloads[i]))
		}
	}
	return out
}

func changeOf(t *testing.T, event map[string]any, field string) (any, any) {
	t.Helper()
	changes, ok := event["changes"].(map[string]any)
	require.True(t, ok, "event has changes")
	c, ok := changes[field].(map[string]any)
	require.True(t, ok, "changes has %s", field)
	return c["before"], c["after"]
}

func TestUpdateSalesOrder_rebookingTheDeliveryRecordsItsChanges(t *testing.T) {
	dec5 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	dec12 := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: dec5, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "12:00"}})
	})}
	outbox := &stubOutboxRepo{}
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		LocalDelivery: &appoms.LocalDeliveryUpdate{Delivery: &omsDomain.LocalDelivery{
			Date: dec12, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed,
		}},
	})

	require.NoError(t, err)
	rebooked := eventsOf(t, outbox, subjectSalesOrderDeliveryRebooked)
	require.Len(t, rebooked, 1)
	assert.Equal(t, "sales-order-1", rebooked[0]["entity_id"])
	before, after := changeOf(t, rebooked[0], "delivery_date")
	assert.Equal(t, "2026-12-05", before)
	assert.Equal(t, "2026-12-12", after)
	before, after = changeOf(t, rebooked[0], "delivery_slot")
	assert.Equal(t, "09:00-12:00", before)
	assert.Equal(t, "09:00-22:00", after)
	before, after = changeOf(t, rebooked[0], "delivery_presence_confirmed_at")
	assert.Nil(t, before)
	assert.Equal(t, "2026-12-08T14:05:00Z", after)
	before, after = changeOf(t, rebooked[0], "ship_by_date")
	assert.Equal(t, "2026-12-05", before)
	assert.Equal(t, "2026-12-12", after)
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderUpdated), "only the delivery changed")
}

func TestUpdateSalesOrder_clearingTheDeliveryRecordsIt(t *testing.T) {
	dec5 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: dec5})
	})}
	outbox := &stubOutboxRepo{}

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		LocalDelivery: &appoms.LocalDeliveryUpdate{Delivery: nil},
	})

	require.NoError(t, err)
	rebooked := eventsOf(t, outbox, subjectSalesOrderDeliveryRebooked)
	require.Len(t, rebooked, 1)
	before, after := changeOf(t, rebooked[0], "delivery_date")
	assert.Equal(t, "2026-12-05", before)
	assert.Nil(t, after)
}

func TestUpdateSalesOrder_theSameDeliveryRecordsNothing(t *testing.T) {
	dec5 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: dec5})
	})}
	outbox := &stubOutboxRepo{}

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		LocalDelivery: &appoms.LocalDeliveryUpdate{Delivery: &omsDomain.LocalDelivery{Date: dec5}},
	})

	require.NoError(t, err)
	assert.Empty(t, outbox.calls)
}

func TestUpdateSalesOrder_headerChangesRecordAnUpdate(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) {
		o.ShippingMethod = "flat_rate"
		o.CustomerNote = "old note"
		o.Shipping = omsDomain.Address{City: "Utrecht", Postcode: "1000 AA"}
	})}
	outbox := &stubOutboxRepo{}
	origins := &stubOrigins{}
	method, note, key := "local_pickup", "new note", "wc_order_new"
	paid := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	_, err := updateUCWithOutbox(t, repo, outbox, origins).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{
		ShippingMethod: &method, CustomerNote: &note, DatePaid: &paid, OrderKey: &key,
		Shipping: &omsDomain.Address{City: "Utrecht", Postcode: "2000 BB"},
	})

	require.NoError(t, err)
	updated := eventsOf(t, outbox, subjectSalesOrderUpdated)
	require.Len(t, updated, 1)
	before, after := changeOf(t, updated[0], "shipping_method")
	assert.Equal(t, "flat_rate", before)
	assert.Equal(t, "local_pickup", after)
	before, after = changeOf(t, updated[0], "customer_note")
	assert.Equal(t, "old note", before)
	assert.Equal(t, "new note", after)
	before, after = changeOf(t, updated[0], "date_paid")
	assert.Nil(t, before)
	assert.Equal(t, "2026-12-08T10:00:00Z", after)
	before, after = changeOf(t, updated[0], "shipping_postcode")
	assert.Equal(t, "1000 AA", before)
	assert.Equal(t, "2000 BB", after)
	before, after = changeOf(t, updated[0], "order_key")
	assert.Equal(t, "", before)
	assert.Equal(t, "wc_order_new", after)
	changes := updated[0]["changes"].(map[string]any)
	assert.NotContains(t, changes, "shipping_city", "an unchanged field is not a change")
	assert.Equal(t, "header_updated", updated[0]["data"].(map[string]any)["reason"])
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderDeliveryRebooked))
}

func TestUpdateSalesOrder_aStatusChangeAloneRaisesOnlyStatusChanged(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(nil)}
	outbox := &stubOutboxRepo{}
	// Cancelled from a pending order with no stock taken: header only.
	status := omsDomain.SalesOrderStatusCancelled

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{Status: &status})

	require.NoError(t, err)
	assert.Empty(t, eventsOf(t, outbox, subjectSalesOrderUpdated), "the status has its own event, never twice in the history")
	changed := eventsOf(t, outbox, subjectSalesOrderStatusChanged)
	require.Len(t, changed, 1)
	before, after := changeOf(t, changed[0], "status")
	assert.Equal(t, "pending", before)
	assert.Equal(t, "cancelled", after)
}

func TestUpdateSalesOrder_aStatusChangeWithOtherChangesLeavesStatusOutOfTheUpdate(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) { o.CustomerNote = "old note" })}
	outbox := &stubOutboxRepo{}
	status, note := omsDomain.SalesOrderStatusCancelled, "new note"

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{Status: &status, CustomerNote: &note})

	require.NoError(t, err)
	updated := eventsOf(t, outbox, subjectSalesOrderUpdated)
	require.Len(t, updated, 1)
	before, after := changeOf(t, updated[0], "customer_note")
	assert.Equal(t, "old note", before)
	assert.Equal(t, "new note", after)
	assert.NotContains(t, updated[0]["changes"], "status")
	changed := eventsOf(t, outbox, subjectSalesOrderStatusChanged)
	require.Len(t, changed, 1)
	before, after = changeOf(t, changed[0], "status")
	assert.Equal(t, "pending", before)
	assert.Equal(t, "cancelled", after)
}

func TestUpdateSalesOrder_anUnchangedHeaderRecordsNothing(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) { o.CustomerNote = "same" })}
	outbox := &stubOutboxRepo{}
	note := "same"

	_, err := updateUCWithOutbox(t, repo, outbox, &stubOrigins{}).Execute(context.Background(), "sales-order-1", appoms.UpdateSalesOrderInput{CustomerNote: &note})

	require.NoError(t, err)
	assert.Empty(t, outbox.calls)
}
