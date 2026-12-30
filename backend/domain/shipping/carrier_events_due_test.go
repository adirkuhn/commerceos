package shipping_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/shipping"
)

// #407: opening a shipment asks the carrier again only after a short
// while, never for a shipment no carrier tracks or one cancelled, and not
// again for a parcel delivered and read since.
func TestShipment_CarrierEventsDue(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	tracked := shipping.Shipment{ExternalShipmentID: "1", Status: 5, UpdatedAt: now.Add(-time.Hour)}
	with := func(f func(*shipping.Shipment)) shipping.Shipment { s := tracked; f(&s); return s }

	for name, tc := range map[string]struct {
		s    shipping.Shipment
		want bool
	}{
		"never read":                  {tracked, true},
		"read a while ago":            {with(func(s *shipping.Shipment) { s.CarrierEventsReadAt = ago(3 * time.Minute) }), true},
		"read just now":               {with(func(s *shipping.Shipment) { s.CarrierEventsReadAt = ago(30 * time.Second) }), false},
		"not tracked by a carrier":    {with(func(s *shipping.Shipment) { s.ExternalShipmentID = "" }), false},
		"cancelled":                   {with(func(s *shipping.Shipment) { s.CancelledAt = ago(time.Hour) }), false},
		"delivered, read since":       {with(func(s *shipping.Shipment) { s.Status = 7; s.CarrierEventsReadAt = ago(10 * time.Minute) }), false},
		"delivered, not read since":   {with(func(s *shipping.Shipment) { s.Status = 7; s.CarrierEventsReadAt = ago(2 * time.Hour) }), true},
		"picked up, read since":       {with(func(s *shipping.Shipment) { s.Status = 9; s.CarrierEventsReadAt = ago(10 * time.Minute) }), false},
		"at a pickup point, read ago": {with(func(s *shipping.Shipment) { s.Status = 8; s.CarrierEventsReadAt = ago(10 * time.Minute) }), true},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.s.CarrierEventsDue(now))
		})
	}
}
