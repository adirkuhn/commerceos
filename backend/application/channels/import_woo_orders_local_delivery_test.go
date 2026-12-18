package channels_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

var dec12 = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

func frozenWooOrder() integrationsDomain.WooOrder {
	wo := simpleWooOrder()
	wo.ShippingMethod, wo.ShippingMethodTitle = "cb_frozen_delivery", "Entrega de congelados"
	wo.LocalDelivery = integrationsDomain.WooLocalDelivery{
		Date: "2026-12-12", Slot: "09:00-22:00", PresenceConfirmedAt: "2026-12-08T14:05:00+00:00",
	}
	return wo
}

func importOnce(t *testing.T, wo integrationsDomain.WooOrder, existing *omsDomain.SalesOrder) (*ordersHarness, *appchannels.ImportOrdersResult) {
	t.Helper()
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	n := 4
	if existing != nil {
		h.salesOrderRepo.byExternalID["501"] = *existing
		n = 2
	}
	result, err := h.newImportUseCase(t, n).Execute(context.Background(), appchannels.ImportWooOrdersInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1",
	})
	require.NoError(t, err)
	return h, result
}

func TestImportWooOrders_createsTheBookedLocalDelivery(t *testing.T) {
	h, _ := importOnce(t, frozenWooOrder(), nil)

	require.Len(t, h.salesOrderRepo.created, 1)
	created := h.salesOrderRepo.created[0]
	require.NotNil(t, created.LocalDelivery)
	assert.Equal(t, dec12, created.LocalDelivery.Date)
	assert.Equal(t, "09:00-22:00", created.LocalDelivery.Slot.String())
	require.NotNil(t, created.LocalDelivery.PresenceConfirmedAt)
	assert.Equal(t, time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC), *created.LocalDelivery.PresenceConfirmedAt)
	require.NotNil(t, created.ShipByDate, "the delivery day drives the due-today views")
	assert.Equal(t, dec12, *created.ShipByDate)
}

func TestImportWooOrders_noDeliveryMetaCreatesACarrierOrder(t *testing.T) {
	h, _ := importOnce(t, simpleWooOrder(), nil)

	require.Len(t, h.salesOrderRepo.created, 1)
	assert.Nil(t, h.salesOrderRepo.created[0].LocalDelivery)
	assert.Nil(t, h.salesOrderRepo.created[0].ShipByDate)
}

func TestImportWooOrders_invalidDeliveryDateImportsWithoutADelivery(t *testing.T) {
	wo := frozenWooOrder()
	wo.LocalDelivery.Date = "12/12/2026"

	h, result := importOnce(t, wo, nil)

	assert.Empty(t, result.Errors, "a bad value is a warning, never an import error")
	require.Len(t, h.salesOrderRepo.created, 1)
	assert.Nil(t, h.salesOrderRepo.created[0].LocalDelivery)
}

func TestImportWooOrders_invalidSlotKeepsTheDeliveryDay(t *testing.T) {
	wo := frozenWooOrder()
	wo.LocalDelivery.Slot = "morning"

	h, result := importOnce(t, wo, nil)

	assert.Empty(t, result.Errors)
	created := h.salesOrderRepo.created[0]
	require.NotNil(t, created.LocalDelivery)
	assert.Equal(t, dec12, created.LocalDelivery.Date)
	assert.True(t, created.LocalDelivery.Slot.IsZero())
}

func existingFrozen(d *omsDomain.LocalDelivery) *omsDomain.SalesOrder {
	o := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusPending, Billing: matchingBilling, Shipping: matchingShipping,
		CustomerID: strPtr("cust-1"), ShippingMethod: "cb_frozen_delivery", ShippingMethodTitle: "Entrega de congelados",
	}
	o.BookLocalDelivery(d)
	return o
}

func TestImportWooOrders_reimportPicksUpARebookedDay(t *testing.T) {
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	before := &omsDomain.LocalDelivery{Date: dec12.AddDate(0, 0, -7), Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed}
	wo := frozenWooOrder()
	wo.Status = "pending"

	h, result := importOnce(t, wo, existingFrozen(before))

	assert.Equal(t, 1, result.Updated)
	require.Len(t, h.updateOrder.calls, 1)
	call := h.updateOrder.calls[0]
	require.NotNil(t, call.LocalDelivery)
	require.NotNil(t, call.LocalDelivery.Delivery)
	assert.Equal(t, dec12, call.LocalDelivery.Delivery.Date)
}

func TestImportWooOrders_reimportOfTheSameDeliveryChangesNothing(t *testing.T) {
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	same := &omsDomain.LocalDelivery{Date: dec12, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed}
	wo := frozenWooOrder()
	wo.Status = "pending"

	h, result := importOnce(t, wo, existingFrozen(same))

	assert.Equal(t, 1, result.Unchanged)
	assert.Empty(t, h.updateOrder.calls)
}

func TestImportWooOrders_reimportPicksUpAShippingMethodChange(t *testing.T) {
	wo := simpleWooOrder()
	wo.Status = "pending"
	wo.ShippingMethod, wo.ShippingMethodTitle = "flat_rate", "PostNL"
	existing := existingFrozen(nil)

	h, result := importOnce(t, wo, existing)

	assert.Equal(t, 1, result.Updated)
	call := h.updateOrder.calls[0]
	require.NotNil(t, call.ShippingMethod)
	assert.Equal(t, "flat_rate", *call.ShippingMethod)
	require.NotNil(t, call.ShippingMethodTitle)
	assert.Equal(t, "PostNL", *call.ShippingMethodTitle)
	assert.Nil(t, call.LocalDelivery, "none before, none now")
}

func TestImportWooOrders_reimportWithAnInvalidDateKeepsTheKnownBooking(t *testing.T) {
	known := &omsDomain.LocalDelivery{Date: dec12, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}}
	wo := frozenWooOrder()
	wo.Status = "pending"
	wo.LocalDelivery.Date = "12/19/2026"

	h, result := importOnce(t, wo, existingFrozen(known))

	assert.Empty(t, result.Errors, "a bad value is a warning, never an import error")
	assert.Equal(t, 1, result.Unchanged, "an invalid date never wipes a known booking")
	assert.Empty(t, h.updateOrder.calls)
}

func TestImportWooOrders_reimportWithoutADateStillClearsTheBooking(t *testing.T) {
	known := &omsDomain.LocalDelivery{Date: dec12}
	wo := simpleWooOrder()
	wo.Status = "pending"
	wo.ShippingMethod, wo.ShippingMethodTitle = "flat_rate", "PostNL"

	h, _ := importOnce(t, wo, existingFrozen(known))

	require.Len(t, h.updateOrder.calls, 1)
	call := h.updateOrder.calls[0]
	require.NotNil(t, call.LocalDelivery, "switched to a carrier: the booking is gone in Woo")
	assert.Nil(t, call.LocalDelivery.Delivery)
}

func knownFrozenBooking() *omsDomain.LocalDelivery {
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	return &omsDomain.LocalDelivery{Date: dec12, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed}
}

func TestImportWooOrders_reimportWithAnInvalidSlotKeepsTheKnownSlot(t *testing.T) {
	wo := frozenWooOrder()
	wo.Status = "pending"
	wo.LocalDelivery.Slot = "morning"

	h, result := importOnce(t, wo, existingFrozen(knownFrozenBooking()))

	assert.Empty(t, result.Errors, "a bad value is a warning, never an import error")
	assert.Equal(t, 1, result.Unchanged, "an invalid slot never wipes the known slot")
	assert.Empty(t, h.updateOrder.calls)
}

func TestImportWooOrders_reimportWithAnInvalidPresenceKeepsTheKnownPresence(t *testing.T) {
	wo := frozenWooOrder()
	wo.Status = "pending"
	wo.LocalDelivery.PresenceConfirmedAt = "yesterday"

	h, result := importOnce(t, wo, existingFrozen(knownFrozenBooking()))

	assert.Empty(t, result.Errors, "a bad value is a warning, never an import error")
	assert.Equal(t, 1, result.Unchanged, "an invalid presence never wipes the known one")
	assert.Empty(t, h.updateOrder.calls)
}

// #180: the known slot belongs to the old day, so a move to a new day
// with an invalid slot clears the slot instead of carrying it over.
func TestImportWooOrders_reimportOfANewDayWithAnInvalidSlotClearsTheSlot(t *testing.T) {
	known := knownFrozenBooking()
	known.Date = dec12.AddDate(0, 0, -7)
	wo := frozenWooOrder()
	wo.Status = "pending"
	wo.LocalDelivery.Slot = "morning"

	h, result := importOnce(t, wo, existingFrozen(known))

	assert.Equal(t, 1, result.Updated)
	require.Len(t, h.updateOrder.calls, 1)
	call := h.updateOrder.calls[0]
	require.NotNil(t, call.LocalDelivery)
	require.NotNil(t, call.LocalDelivery.Delivery)
	assert.Equal(t, dec12, call.LocalDelivery.Delivery.Date, "the valid new day is taken")
	assert.True(t, call.LocalDelivery.Delivery.Slot.IsZero(), "the old day's slot is not carried to the new day")
	require.NotNil(t, call.LocalDelivery.Delivery.PresenceConfirmedAt, "a valid presence from Woo is taken")
}

func TestImportWooOrders_reimportWithoutASlotOrPresenceStillClearsThem(t *testing.T) {
	wo := frozenWooOrder()
	wo.Status = "pending"
	wo.LocalDelivery.Slot, wo.LocalDelivery.PresenceConfirmedAt = "", ""

	h, result := importOnce(t, wo, existingFrozen(knownFrozenBooking()))

	assert.Equal(t, 1, result.Updated)
	require.Len(t, h.updateOrder.calls, 1)
	call := h.updateOrder.calls[0]
	require.NotNil(t, call.LocalDelivery)
	require.NotNil(t, call.LocalDelivery.Delivery)
	assert.Equal(t, dec12, call.LocalDelivery.Delivery.Date)
	assert.True(t, call.LocalDelivery.Delivery.Slot.IsZero(), "gone from Woo: cleared")
	assert.Nil(t, call.LocalDelivery.Delivery.PresenceConfirmedAt, "gone from Woo: cleared")
}
