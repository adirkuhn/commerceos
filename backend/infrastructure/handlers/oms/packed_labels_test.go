package oms

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fakeOrderLabels struct {
	out map[string]shippingDomain.Shipment
	err error
}

func (f fakeOrderLabels) Execute(context.Context, []string) (map[string]shippingDomain.Shipment, error) {
	return f.out, f.err
}

func TestPackedLabelsFromShipping(t *testing.T) {
	got, err := packedLabelsFromShipping{fakeOrderLabels{out: map[string]shippingDomain.Shipment{
		"so-1": {ID: "sh-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3S1", TrackingURL: "https://t"},
	}}}.LabelsFor(context.Background(), []string{"so-1"})

	require.NoError(t, err)
	assert.Equal(t, map[string]appoms.PackedLabel{"so-1": {ShipmentID: "sh-1", Carrier: int(shippingDomain.CarrierPostNL), Barcode: "3S1", TrackingURL: "https://t"}}, got)

	boom := errors.New("boom")
	_, err = packedLabelsFromShipping{fakeOrderLabels{err: boom}}.LabelsFor(context.Background(), nil)
	assert.ErrorIs(t, err, boom)
}
