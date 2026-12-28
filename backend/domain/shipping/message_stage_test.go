package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/shipping"
)

// #343: the raw carrier code decides the stage; pickup points report
// "delivered" as main status.
func TestMessageStageOf(t *testing.T) {
	for code, want := range map[int]shipping.MessageStage{
		2: shipping.StageLabelCreated, 3: shipping.StageWithCarrier, 4: shipping.StageWithCarrier, 5: shipping.StageOutForDelivery,
		6: shipping.StageWithCarrier, 7: shipping.StageDelivered, 8: shipping.StagePickupReady, 9: shipping.StageDelivered,
		10: shipping.StageProblem, 19: shipping.StagePickupReady,
	} {
		got, ok := shipping.MessageStageOf(code)
		assert.True(t, ok, code)
		assert.Equal(t, want, got, code)
	}
	for _, code := range []int{0, 12, 13, 14, 16, 17, 30} {
		_, ok := shipping.MessageStageOf(code)
		assert.False(t, ok, code)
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
