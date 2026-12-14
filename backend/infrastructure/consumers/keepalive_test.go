package consumers

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// A handler that works longer than the consumer's ack wait tells JetStream
// it is still at it, so the message is not delivered again meanwhile; once
// the handler is done, it stops.
func TestKeepAliveSaysInProgressWhileTheHandlerWorks(t *testing.T) {
	var said atomic.Int32
	handler := keepAlive(10*time.Millisecond, func(*nats.Msg) error { said.Add(1); return nil },
		func(*nats.Msg) { time.Sleep(55 * time.Millisecond) })

	handler(&nats.Msg{})
	after := said.Load()
	if after < 3 {
		t.Fatalf("said in progress %d times during 55ms at 10ms, want at least 3", after)
	}
	time.Sleep(40 * time.Millisecond)
	if said.Load() != after {
		t.Errorf("kept saying in progress after the handler returned")
	}
}

func TestKeepAliveSaysNothingForAQuickHandler(t *testing.T) {
	var said atomic.Int32
	calls := 0
	keepAlive(50*time.Millisecond, func(*nats.Msg) error { said.Add(1); return nil },
		func(*nats.Msg) { calls++ })(&nats.Msg{})

	if calls != 1 || said.Load() != 0 {
		t.Errorf("calls = %d, in progress = %d; want 1 and 0", calls, said.Load())
	}
}

// The interval is under the shortest ack wait JetStream uses for these
// consumers (the first BackOff entry), with room for a slow round trip.
func TestInProgressEveryIsWellUnderTheShortestAckWait(t *testing.T) {
	if InProgressEvery*2 > BackoffSchedule[0] {
		t.Errorf("InProgressEvery = %v, want at most half of %v", InProgressEvery, BackoffSchedule[0])
	}
}
