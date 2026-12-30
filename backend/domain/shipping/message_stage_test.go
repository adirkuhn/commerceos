package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/shipping"
)

// #343: the raw carrier code decides the stage; pickup points report
// "delivered" as main status. Every carrier reads these codes the same.
func TestMessageStageOf(t *testing.T) {
	for code, want := range map[int]shipping.MessageStage{
		2: shipping.StageLabelCreated, 3: shipping.StageWithCarrier, 4: shipping.StageWithCarrier,
		6: shipping.StageWithCarrier, 7: shipping.StageDelivered, 8: shipping.StagePickupReady, 9: shipping.StageDelivered,
		10: shipping.StageProblem, 19: shipping.StagePickupReady,
	} {
		for _, carrier := range []shipping.Carrier{shipping.CarrierPostNL, shipping.CarrierDPD, shipping.CarrierBpost} {
			got, ok := shipping.MessageStageOf(carrier, code, "")
			assert.True(t, ok, code)
			assert.Equal(t, want, got, code)
		}
	}
	for _, code := range []int{0, 12, 13, 14, 16, 17, 30} {
		_, ok := shipping.MessageStageOf(shipping.CarrierPostNL, code, "")
		assert.False(t, ok, code)
	}
}

// #406: status 5 means "out for delivery" only where the carrier's own
// event says so. DPD reaches 5 the evening it collects the parcel
// ("05" Onderweg); its real "out for delivery" is "03". PostNL's 5 is
// the driver on the way, except K70 (missed, going to a pickup point).
// A carrier with no known codes gets the careful reading: none.
func TestMessageStageOf_outForDeliveryByCarrier(t *testing.T) {
	for name, tc := range map[string]struct {
		carrier shipping.Carrier
		event   string
		want    bool
	}{
		"dpd out for delivery":       {shipping.CarrierDPD, "03", true},
		"dpd on its way (collected)": {shipping.CarrierDPD, "05", false},
		"dpd between depots":         {shipping.CarrierDPD, "BetweenDepots", false},
		"dpd consolidation":          {shipping.CarrierDPD, "Consolidation", false},
		"dpd failed attempt":         {shipping.CarrierDPD, "14", false},
		"dpd back at the depot":      {shipping.CarrierDPD, "04", false},
		"dpd no code":                {shipping.CarrierDPD, "", false},
		"postnl driver on the way":   {shipping.CarrierPostNL, "J05", true},
		"postnl no code (direct)":    {shipping.CarrierPostNL, "", true},
		"postnl missed":              {shipping.CarrierPostNL, "K70", false},
		"bpost":                      {shipping.CarrierBpost, "", false},
		"dhl":                        {shipping.CarrierDHLForYou, "03", false},
		"unknown carrier":            {shipping.Carrier(99), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := shipping.MessageStageOf(tc.carrier, 5, tc.event)
			assert.Equal(t, tc.want, ok)
			if tc.want {
				assert.Equal(t, shipping.StageOutForDelivery, got)
			}
		})
	}
}

func TestShouldMessage(t *testing.T) {
	s := shipping.ShouldMessage
	assert.True(t, s(shipping.StageWithCarrier, nil))
	assert.False(t, s(shipping.StageWithCarrier, []shipping.MessageStage{shipping.StageWithCarrier}), "once per stage")
	assert.True(t, s(shipping.StageDelivered, []shipping.MessageStage{shipping.StageWithCarrier}), "a skipped stage is fine")
	assert.False(t, s(shipping.StageWithCarrier, []shipping.MessageStage{shipping.StageDelivered}), "late: nothing after delivered")
	assert.False(t, s(shipping.StageOutForDelivery, []shipping.MessageStage{shipping.StagePickupReady}))
	assert.True(t, s(shipping.StageDelivered, []shipping.MessageStage{shipping.StagePickupReady}), "picked up after the pickup point")
	assert.True(t, s(shipping.StageProblem, []shipping.MessageStage{shipping.StageWithCarrier}))
	assert.False(t, s(shipping.StageProblem, []shipping.MessageStage{shipping.StageDelivered}))
	assert.False(t, s(shipping.StageProblem, []shipping.MessageStage{shipping.StageProblem}))
	assert.True(t, s(shipping.StageDelivered, []shipping.MessageStage{shipping.StageWithCarrier, shipping.StageProblem}), "a problem does not block delivery")
}
