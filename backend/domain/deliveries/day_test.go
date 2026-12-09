package deliveries

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func stop(number, slotStart string) Stop {
	o := omsDomain.SalesOrder{Number: number}
	o.BookLocalDelivery(&omsDomain.LocalDelivery{Slot: omsDomain.DeliverySlot{Start: slotStart, End: "22:00"}})
	return Stop{Order: o}
}

func TestNewDay_SortsByTimeRangeThenNumber(t *testing.T) {
	noSlot := Stop{Order: omsDomain.SalesOrder{Number: "1000", LocalDelivery: &omsDomain.LocalDelivery{}}}
	day := NewDay(time.Time{}, []Stop{stop("1003", "14:00"), noSlot, stop("1002", "09:00"), stop("1001", "09:00")})

	var got []string
	for _, s := range day.Stops {
		got = append(got, s.Order.Number)
	}
	assert.Equal(t, []string{"1001", "1002", "1003", "1000"}, got)
}

func TestStop_HasColdChain(t *testing.T) {
	assert.True(t, Stop{Lines: []StopLine{{}, {ColdChain: true}}}.HasColdChain())
	assert.False(t, Stop{Lines: []StopLine{{}}}.HasColdChain())
}

func TestDeliverableStatuses_LeaveOutCancelledFailedRefunded(t *testing.T) {
	got := DeliverableStatuses()

	assert.NotContains(t, got, omsDomain.SalesOrderStatusCancelled)
	assert.NotContains(t, got, omsDomain.SalesOrderStatusFailed)
	assert.NotContains(t, got, omsDomain.SalesOrderStatusRefunded)
	assert.Contains(t, got, omsDomain.SalesOrderStatusProcessing)
}
