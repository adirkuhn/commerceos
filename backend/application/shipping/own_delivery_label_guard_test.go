package shipping_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fakeLabelCreator struct {
	called bool
}

func (f *fakeLabelCreator) Execute(context.Context, appshipping.CreateShipmentInput) (*shippingDomain.Shipment, error) {
	f.called = true
	return &shippingDomain.Shipment{ID: "shipment-1"}, nil
}

type fakeGuardedExporter struct {
	called bool
}

func (f *fakeGuardedExporter) Execute(context.Context, appshipping.ExportMyParcelOrderInput) (*shippingDomain.MyParcelFulfilmentOrder, error) {
	f.called = true
	return &shippingDomain.MyParcelFulfilmentOrder{}, nil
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

type fakeModules struct {
	on  []settingsDomain.Module
	err error
}

func (f *fakeModules) Enabled(_ context.Context, id settingsDomain.Module) (bool, error) {
	return slices.Contains(f.on, id), f.err
}

func allModules() *fakeModules {
	return &fakeModules{on: []settingsDomain.Module{settingsDomain.ModuleShipping, settingsDomain.ModuleDeliveries}}
}

// shippingOnly is a shop that maps its methods but has no delivery list.
func shippingOnly() *fakeModules {
	return &fakeModules{on: []settingsDomain.Module{settingsDomain.ModuleShipping}}
}

func checkFor(t *testing.T, dbCalls int, orders fakeOrderFinder, methods fakeOwnDeliveryMethods, modules *fakeModules) *appshipping.OwnDeliveryCheck {
	return appshipping.NewOwnDeliveryCheck(newMockGormDB(t, dbCalls), orders, methods, modules)
}

func guardFor(t *testing.T, order *omsDomain.SalesOrder, methods omsDomain.OwnDeliveryMethods) (*appshipping.OwnDeliveryLabelGuard, *fakeLabelCreator) {
	inner := &fakeLabelCreator{}
	check := checkFor(t, 1, fakeOrderFinder{order: order}, fakeOwnDeliveryMethods{methods: methods}, allModules())
	return appshipping.NewOwnDeliveryLabelGuard(inner, check), inner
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

func TestOwnDeliveryCheck_ModulesOffLetARegularOrderThrough(t *testing.T) {
	// No settings read: a shop without the Shipping module maps no methods.
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "flat_rate"}}, fakeOwnDeliveryMethods{err: errors.New("not read")}, &fakeModules{})
	inner := &fakeLabelCreator{}

	_, err := appshipping.NewOwnDeliveryLabelGuard(inner, check).Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	require.NoError(t, err)
	assert.True(t, inner.called)
}

func TestOwnDeliveryCheck_ABookedDeliveryIsRefusedWithShippingOff(t *testing.T) {
	// The booking lives on the order: no module setting turns it into a carrier order.
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "flat_rate", LocalDelivery: &omsDomain.LocalDelivery{}}},
		fakeOwnDeliveryMethods{err: errors.New("not read")}, &fakeModules{})
	inner := &fakeLabelCreator{}

	_, err := appshipping.NewOwnDeliveryLabelGuard(inner, check).Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrOwnDeliveryNoCarrierLabel)
	assert.False(t, inner.called)
}

func TestOwnDeliveryCheck_ABookedDeliveryIsNotExportedWithShippingOff(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{LocalDelivery: &omsDomain.LocalDelivery{}}},
		fakeOwnDeliveryMethods{}, &fakeModules{})
	inner := &fakeGuardedExporter{}

	_, err := appshipping.NewOwnDeliveryExportGuard(inner, check).Execute(context.Background(), appshipping.ExportMyParcelOrderInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrOwnDeliveryNoCarrierLabel)
	assert.False(t, inner.called)
}

func TestOwnDeliveryCheck_AMappedMethodIsRefusedWithDeliveriesOff(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "cb_frozen_delivery"}},
		fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}}, shippingOnly())

	assert.ErrorIs(t, check.Allow(context.Background(), "so-1"), omsDomain.ErrOwnDeliveryNoCarrierLabel)
}

func TestOwnDeliveryCheck_ABookedDeliveryIsRefusedWithDeliveriesOffAndAnUnmappedMethod(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "flat_rate", LocalDelivery: &omsDomain.LocalDelivery{}}},
		fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}}, shippingOnly())

	assert.ErrorIs(t, check.Allow(context.Background(), "so-1"), omsDomain.ErrOwnDeliveryNoCarrierLabel)
}

func TestOwnDeliveryCheck_ARegularOrderIsAllowedWithDeliveriesOff(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "flat_rate"}},
		fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}}, shippingOnly())

	assert.NoError(t, check.Allow(context.Background(), "so-1"))
}

func TestOwnDeliveryCheck_ModuleErrorStopsIt(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{}}, fakeOwnDeliveryMethods{}, &fakeModules{err: errors.New("db down")})
	inner := &fakeLabelCreator{}

	_, err := appshipping.NewOwnDeliveryLabelGuard(inner, check).Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.Error(t, err)
	assert.False(t, inner.called)
}

func TestOwnDeliveryCheck_SettingsErrorStopsIt(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{}}, fakeOwnDeliveryMethods{err: errors.New("db down")}, allModules())
	inner := &fakeLabelCreator{}

	_, err := appshipping.NewOwnDeliveryLabelGuard(inner, check).Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.Error(t, err)
	assert.False(t, inner.called)
}

func TestOwnDeliveryCheck_MissingOrderIsNotFound(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{err: omsDomain.ErrSalesOrderNotFound}, fakeOwnDeliveryMethods{}, allModules())
	inner := &fakeLabelCreator{}

	_, err := appshipping.NewOwnDeliveryLabelGuard(inner, check).Execute(context.Background(), appshipping.CreateShipmentInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderNotFound)
	assert.False(t, inner.called)
}

func TestOwnDeliveryExportGuard_OwnDeliveryIsNotExportedToMyParcel(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "own_van"}}, fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"own_van"}}, allModules())
	inner := &fakeGuardedExporter{}

	_, err := appshipping.NewOwnDeliveryExportGuard(inner, check).Execute(context.Background(), appshipping.ExportMyParcelOrderInput{SalesOrderID: "so-1"})

	assert.ErrorIs(t, err, omsDomain.ErrOwnDeliveryNoCarrierLabel)
	assert.False(t, inner.called)
}

func TestOwnDeliveryExportGuard_CarrierOrderIsExported(t *testing.T) {
	check := checkFor(t, 1, fakeOrderFinder{order: &omsDomain.SalesOrder{ShippingMethod: "flat_rate"}}, fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"own_van"}}, allModules())
	inner := &fakeGuardedExporter{}

	_, err := appshipping.NewOwnDeliveryExportGuard(inner, check).Execute(context.Background(), appshipping.ExportMyParcelOrderInput{SalesOrderID: "so-1"})

	require.NoError(t, err)
	assert.True(t, inner.called)
}
