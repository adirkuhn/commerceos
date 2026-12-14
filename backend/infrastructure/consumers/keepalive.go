package consumers

import (
	"time"

	"github.com/nats-io/nats.go"
)

// InProgressEvery is how often a handler still at work tells JetStream so.
// A consumer with a BackOff schedule waits only BackoffSchedule[0] (5s) for
// the first ack: a handler that takes longer, such as reading a photo with
// OCR, would otherwise have its message delivered again while it works.
const InProgressEvery = 2 * time.Second

// KeepAlive wraps a handler so that, while it works, JetStream hears every
// InProgressEvery that the message is in progress and does not deliver it
// again. A quick handler sends nothing.
func KeepAlive(handler nats.MsgHandler) nats.MsgHandler {
	return keepAlive(InProgressEvery, func(m *nats.Msg) error { return m.InProgress() }, handler)
}

func keepAlive(every time.Duration, inProgress func(*nats.Msg) error, handler nats.MsgHandler) nats.MsgHandler {
	return func(msg *nats.Msg) {
		done := make(chan struct{})
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			tick := time.NewTicker(every)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					_ = inProgress(msg) // a lost one only risks the delivery this guards against
				}
			}
		}()
		defer func() { close(done); <-stopped }()
		handler(msg)
	}
}
