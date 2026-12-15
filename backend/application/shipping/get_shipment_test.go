package shipping_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

func noOverride() *fakeShippingCarrierOverrideRepo {
	return &fakeShippingCarrierOverrideRepo{
		findByConnectionAndCarrierFn: func(context.Context, string, shippingDomain.Carrier) (*shippingDomain.ShippingCarrierOverride, error) {
			return nil, nil
		},
	}
}

func shipmentRepoReturning(s *shippingDomain.Shipment, err error) *fakeShipmentRepo {
	return &fakeShipmentRepo{findByIDFn: func(_ context.Context, _ string) (*shippingDomain.Shipment, error) { return s, err }}
}

func TestGetShipment_returnsTheShipment(t *testing.T) {
	want := &shippingDomain.Shipment{ID: "s-1", SalesOrderID: "order-1", ConnectionID: "conn-1", Carrier: shippingDomain.CarrierDPD, Barcode: "05162815629376", TrackingURL: "https://myparcel-default/x"}
	var gotID string
	repo := &fakeShipmentRepo{findByIDFn: func(_ context.Context, id string) (*shippingDomain.Shipment, error) { gotID = id; return want, nil }}
	uc := appshipping.NewGetShipmentUseCase(newMockGormDB(t, 1), repo, noOverride())

	got, err := uc.Execute(context.Background(), "s-1")

	require.NoError(t, err)
	assert.Equal(t, "s-1", gotID)
	assert.Equal(t, *want, *got)
}

func TestGetShipment_appliesConfiguredCarrierTrackingTemplate(t *testing.T) {
	s := &shippingDomain.Shipment{ID: "s-1", ConnectionID: "conn-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1", RecipientPostalCode: "1251 SB", TrackingURL: "https://myparcel-default/x"}
	tmpl := "https://postnl.nl/tracktrace/?B={barcode}&P={postcode}&D=NL&T=C&L=EN"
	overrides := &fakeShippingCarrierOverrideRepo{
		findByConnectionAndCarrierFn: func(context.Context, string, shippingDomain.Carrier) (*shippingDomain.ShippingCarrierOverride, error) {
			return &shippingDomain.ShippingCarrierOverride{TrackingURLTemplate: &tmpl}, nil
		},
	}
	uc := appshipping.NewGetShipmentUseCase(newMockGormDB(t, 1), shipmentRepoReturning(s, nil), overrides)

	got, err := uc.Execute(context.Background(), "s-1")

	require.NoError(t, err)
	assert.Equal(t, "https://postnl.nl/tracktrace/?B=3SMYPA1&P=1251%20SB&D=NL&T=C&L=EN", got.TrackingURL)
}

func TestGetShipment_unknownShipmentIsNotFound(t *testing.T) {
	uc := appshipping.NewGetShipmentUseCase(newMockGormDB(t, 1), shipmentRepoReturning(nil, shippingDomain.ErrShipmentNotFound), noOverride())

	_, err := uc.Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, shippingDomain.ErrShipmentNotFound)
}

func TestGetShipment_passesRepositoryErrorsOn(t *testing.T) {
	boom := errors.New("db down")
	t.Run("shipment", func(t *testing.T) {
		uc := appshipping.NewGetShipmentUseCase(newMockGormDB(t, 1), shipmentRepoReturning(nil, boom), noOverride())
		_, err := uc.Execute(context.Background(), "s-1")
		assert.ErrorIs(t, err, boom)
	})
	t.Run("override", func(t *testing.T) {
		overrides := &fakeShippingCarrierOverrideRepo{
			findByConnectionAndCarrierFn: func(context.Context, string, shippingDomain.Carrier) (*shippingDomain.ShippingCarrierOverride, error) {
				return nil, boom
			},
		}
		uc := appshipping.NewGetShipmentUseCase(newMockGormDB(t, 1), shipmentRepoReturning(&shippingDomain.Shipment{ID: "s-1"}, nil), overrides)
		_, err := uc.Execute(context.Background(), "s-1")
		assert.ErrorIs(t, err, boom)
	})
}
