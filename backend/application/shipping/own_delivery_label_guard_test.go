package shipping_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fakeLabelCreator struct {
	called bool
}

func (f *fakeLabelCreator) Execute(context.Context, appshipping.CreateShipmentInput) (*shippingDomain.Shipment, error) {
	f.called = true
	return &shippingDomain.Shipment{ID: "shipment-1"}, nil
}

type fakeOrderFinder struct {
	order *omsDomain.SalesOrder
	err   error
}

func (f fakeOrderFinder) FindByID(context.Context, string) (*omsDomain.SalesOrder, error) {
	return f.order, f.err
}

type fakeOwnDeliveryMethods struct {
	methods omsDomain.OwnDeliveryMethods
	err     error
}

func (f fakeOwnDeliveryMethods) OwnDeliveryMethods(context.Context) (omsDomain.OwnDeliveryMethods, error) {
	return f.methods, f.err
}

func guardFor(t *testing.T, order *omsDomain.SalesOrder, methods omsDomain.OwnDeliveryMethods) (*appshipping.OwnDeliveryLabelGuard, *fakeLabelCreator) {
	inner := &fakeLabelCreator{}
	return appshipping.NewOwnDeliveryLabelGuard(inner, newMockGormDB(t, 1), fakeOrderFinder{order: order}, fakeOwnDeliveryMethods{methods: methods}), inner
}

func TestOwnDeliveryLabelGuard_CarrierOrderGetsItsLabel(t *testing.T) {
	guard, inner := guardFor(t, &omsDomain.SalesOrder{ShippingMethod: "flat_rate"}, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"})

	s, err := guard.Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	require.NoError(t, err)
	assert.Equal(t, "shipment-1", s.ID)
	assert.True(t, inner.called)
}

func TestOwnDeliveryLabelGuard_OwnDeliveryMethodIsRefused(t *testing.T) {
	guard, inner := guardFor(t, &omsDomain.SalesOrder{ShippingMethod: "cb_frozen_delivery"}, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"})

	_, err := guard.Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrOwnDeliveryNoCarrierLabel)
	assert.False(t, inner.called, "no carrier is called, no label is bought")
}

func TestOwnDeliveryLabelGuard_BookedDeliveryIsRefusedEvenWithoutSettings(t *testing.T) {
	guard, inner := guardFor(t, &omsDomain.SalesOrder{LocalDelivery: &omsDomain.LocalDelivery{}}, nil)

	_, err := guard.Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrOwnDeliveryNoCarrierLabel)
	assert.False(t, inner.called)
}

func TestOwnDeliveryLabelGuard_SettingsErrorStopsIt(t *testing.T) {
	inner := &fakeLabelCreator{}
	guard := appshipping.NewOwnDeliveryLabelGuard(inner, newMockGormDB(t, 0), fakeOrderFinder{order: &omsDomain.SalesOrder{}}, fakeOwnDeliveryMethods{err: errors.New("db down")})

	_, err := guard.Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.Error(t, err)
	assert.False(t, inner.called)
}

func TestOwnDeliveryLabelGuard_MissingOrderIsNotFound(t *testing.T) {
	inner := &fakeLabelCreator{}
	guard := appshipping.NewOwnDeliveryLabelGuard(inner, newMockGormDB(t, 1), fakeOrderFinder{err: omsDomain.ErrSalesOrderNotFound}, fakeOwnDeliveryMethods{})

	_, err := guard.Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderNotFound)
	assert.False(t, inner.called)
}
