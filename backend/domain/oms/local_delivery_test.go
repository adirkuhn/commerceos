package oms

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseLocalDelivery_AllFields(t *testing.T) {
	d, err := ParseLocalDelivery("2026-12-12", "09:00-22:00", "2026-12-08T14:05:00Z")

	require.NoError(t, err)
	require.NotNil(t, d)
	assert.Equal(t, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), d.Date)
	assert.Equal(t, DeliverySlot{Start: "09:00", End: "22:00"}, d.Slot)
	require.NotNil(t, d.PresenceConfirmedAt)
	assert.Equal(t, time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC), *d.PresenceConfirmedAt)
}

func TestParseLocalDelivery_NoDateMeansNoDelivery(t *testing.T) {
	d, err := ParseLocalDelivery("", "09:00-22:00", "")

	require.NoError(t, err)
	assert.Nil(t, d)
}

func TestParseLocalDelivery_InvalidDateMeansNoDelivery(t *testing.T) {
	d, err := ParseLocalDelivery("12-12-2026", "09:00-22:00", "")

	assert.True(t, errors.Is(err, ErrInvalidDeliveryDate))
	assert.Nil(t, d)
}

func TestParseLocalDelivery_InvalidSlotKeepsTheDate(t *testing.T) {
	for _, slot := range []string{"9-22", "09:00", "22:00-09:00", "25:00-26:00", "09:00-09:00"} {
		t.Run(slot, func(t *testing.T) {
			d, err := ParseLocalDelivery("2026-12-12", slot, "")

			assert.True(t, errors.Is(err, ErrInvalidDeliverySlot))
			require.NotNil(t, d)
			assert.True(t, d.Slot.IsZero())
		})
	}
}

func TestParseLocalDelivery_MissingSlotIsFine(t *testing.T) {
	d, err := ParseLocalDelivery("2026-12-12", "", "")

	require.NoError(t, err)
	require.NotNil(t, d)
	assert.True(t, d.Slot.IsZero())
	assert.Nil(t, d.PresenceConfirmedAt)
}

func TestParseLocalDelivery_InvalidPresenceKeepsTheRest(t *testing.T) {
	d, err := ParseLocalDelivery("2026-12-12", "09:00-22:00", "yesterday")

	assert.True(t, errors.Is(err, ErrInvalidDeliveryPresence))
	require.NotNil(t, d)
	assert.Equal(t, "09:00", d.Slot.Start)
	assert.Nil(t, d.PresenceConfirmedAt)
}

func TestParseLocalDelivery_TrimsSpaces(t *testing.T) {
	d, err := ParseLocalDelivery(" 2026-12-12 ", " 09:00 - 22:00 ", "")

	require.NoError(t, err)
	assert.Equal(t, DeliverySlot{Start: "09:00", End: "22:00"}, d.Slot)
}

func TestDeliverySlot_String(t *testing.T) {
	assert.Equal(t, "09:00-22:00", DeliverySlot{Start: "09:00", End: "22:00"}.String())
	assert.Equal(t, "", DeliverySlot{}.String())
}

func TestBookLocalDelivery_SetsShipByDate(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	o := &SalesOrder{}

	o.BookLocalDelivery(&LocalDelivery{Date: day})

	require.NotNil(t, o.LocalDelivery)
	require.NotNil(t, o.ShipByDate)
	assert.Equal(t, day, *o.ShipByDate)
}

func TestBookLocalDelivery_NilClearsABookedDelivery(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	o := &SalesOrder{}
	o.BookLocalDelivery(&LocalDelivery{Date: day})

	o.BookLocalDelivery(nil)

	assert.Nil(t, o.LocalDelivery)
	assert.Nil(t, o.ShipByDate)
}

func TestBookLocalDelivery_NilKeepsAnotherSourcesShipBy(t *testing.T) {
	shipBy := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	o := &SalesOrder{ShipByDate: &shipBy}

	o.BookLocalDelivery(nil)

	require.NotNil(t, o.ShipByDate)
	assert.Equal(t, shipBy, *o.ShipByDate)
}

func TestIsOwnDelivery(t *testing.T) {
	methods := OwnDeliveryMethods{"cb_frozen_delivery", "own_van"}

	assert.True(t, SalesOrder{ShippingMethod: "own_van"}.IsOwnDelivery(methods))
	assert.True(t, SalesOrder{LocalDelivery: &LocalDelivery{}}.IsOwnDelivery(nil), "a booked delivery is always own delivery")
	assert.False(t, SalesOrder{ShippingMethod: "flat_rate"}.IsOwnDelivery(methods))
	assert.False(t, SalesOrder{}.IsOwnDelivery(methods))
}

func TestCanCreateCarrierLabel(t *testing.T) {
	methods := OwnDeliveryMethods{"cb_frozen_delivery"}

	assert.NoError(t, SalesOrder{ShippingMethod: "flat_rate"}.CanCreateCarrierLabel(methods))
	assert.ErrorIs(t, SalesOrder{ShippingMethod: "cb_frozen_delivery"}.CanCreateCarrierLabel(methods), ErrOwnDeliveryNoCarrierLabel)
}

func TestOwnDeliveryMethods_Normalize(t *testing.T) {
	got := NewOwnDeliveryMethods([]string{" own_van ", "", "cb_frozen_delivery", "own_van"})

	assert.Equal(t, OwnDeliveryMethods{"cb_frozen_delivery", "own_van"}, got)
}
