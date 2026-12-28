package shipping

import (
	"context"
	"slices"
)

// MessageStage is a point in a parcel's journey the customer is told about
// (#343): one message per shipment and stage.
type MessageStage string

const (
	StageLabelCreated   MessageStage = "label_created"
	StageWithCarrier    MessageStage = "with_carrier"
	StageOutForDelivery MessageStage = "out_for_delivery"
	StagePickupReady    MessageStage = "pickup_ready"
	StageDelivered      MessageStage = "delivered"
	// StageProblem: the parcel goes back to the shop (a return shipment).
	StageProblem MessageStage = "problem"
)

// MessageStages is every stage, in the order a parcel goes through them.
var MessageStages = []MessageStage{StageLabelCreated, StageWithCarrier, StageOutForDelivery, StagePickupReady, StageDelivered, StageProblem}

// stageByCode maps the carrier status codes (MyParcel's scale, which PostNL
// is mapped onto -- see MyParcelStatusLabel) to a stage. The raw code
// decides, not status_main: a parcel at a pickup point (8, 19) reports
// "delivered" as its main status. Codes not here (printed, credited,
// expired, cancelled, inactive) tell the customer nothing.
var stageByCode = map[int]MessageStage{
	1: StageLabelCreated, 2: StageLabelCreated,
	3: StageWithCarrier, 4: StageWithCarrier, 6: StageWithCarrier,
	5: StageOutForDelivery,
	8: StagePickupReady, 19: StagePickupReady,
	7: StageDelivered, 9: StageDelivered,
	10: StageProblem, 11: StageProblem,
}

// MessageStageOf is the stage a carrier status code means; false when it
// means none.
func MessageStageOf(statusCode int) (MessageStage, bool) {
	s, ok := stageByCode[statusCode]
	return s, ok
}

func (s MessageStage) rank() int { return slices.Index(MessageStages, s) }

// ShouldMessage reports whether reaching stage, after the stages already
// told, is a new message: never the same stage twice, and never a stage
// that comes before one already told (a late or out-of-order status: no
// "with the carrier" after "delivered"). A problem is told once, unless
// the parcel was already at a pickup point or delivered.
func ShouldMessage(stage MessageStage, told []MessageStage) bool {
	if slices.Contains(told, stage) {
		return false
	}
	for _, t := range told {
		if stage == StageProblem {
			if t == StagePickupReady || t == StageDelivered {
				return false
			}
			continue
		}
		if t != StageProblem && t.rank() > stage.rank() {
			return false
		}
	}
	return true
}

// MessageStageRepository keeps which stages each shipment's customer was
// told about.
type MessageStageRepository interface {
	// Told is the stages already told for shipment.
	Told(ctx context.Context, shipmentID string) ([]MessageStage, error)
	// Add records stage as told; false (no error) when it already was --
	// two status updates at once tell it once.
	Add(ctx context.Context, shipmentID string, stage MessageStage) (bool, error)
}
