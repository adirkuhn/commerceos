package messagecenter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/domain/locale"
)

func window(t *testing.T) *deliverywindow.Window {
	t.Helper()
	w, ok := deliverywindow.New(time.Date(2019, 2, 19, 16, 15, 0, 0, time.UTC), time.Date(2019, 2, 19, 18, 45, 0, 0, time.UTC), "expected", "Europe/Amsterdam")
	require.True(t, ok)
	return &w
}

var empty = map[string]any{"delivery_date": "", "delivery_from": "", "delivery_until": "", "delivery_today": false}

func TestDeliveryVariables(t *testing.T) {
	w := window(t)
	morning := time.Date(2019, 2, 19, 8, 0, 0, 0, time.UTC)
	dayBefore := time.Date(2019, 2, 18, 12, 0, 0, 0, time.UTC)

	assert.Equal(t, map[string]any{"delivery_date": "", "delivery_from": "17:15", "delivery_until": "19:45", "delivery_today": true},
		DeliveryVariables(w, "out_for_delivery", morning, locale.English), "today: only the times")
	assert.Equal(t, map[string]any{"delivery_date": "dinsdag 19 februari", "delivery_from": "17:15", "delivery_until": "19:45", "delivery_today": false},
		DeliveryVariables(w, "with_carrier", dayBefore, locale.Dutch))

	assert.Equal(t, empty, DeliveryVariables(nil, "out_for_delivery", morning, locale.English), "unknown")
	assert.Equal(t, empty, DeliveryVariables(w, "out_for_delivery", time.Date(2019, 2, 19, 19, 0, 0, 0, time.UTC), locale.English), "ended")
	for _, stage := range []string{"delivered", "problem", "pickup_ready", "label_created", ""} {
		assert.Equal(t, empty, DeliveryVariables(w, stage, morning, locale.English), "never in %q", stage)
	}
}

// #406: delivery_today only when the window starts today in its own time
// zone -- not the server's: 23:30 UTC on the 18th is already the 19th in
// Amsterdam.
func TestDeliveryVariables_todayIsTheWindowsOwnDay(t *testing.T) {
	late, ok := deliverywindow.New(time.Date(2019, 2, 19, 22, 0, 0, 0, time.UTC), time.Date(2019, 2, 19, 22, 59, 0, 0, time.UTC), "expected", "Europe/Amsterdam")
	require.True(t, ok)
	today := func(now time.Time) any {
		return DeliveryVariables(&late, "out_for_delivery", now, locale.English)["delivery_today"]
	}

	assert.Equal(t, true, today(time.Date(2019, 2, 18, 23, 30, 0, 0, time.UTC)), "00:30 on the 19th in Amsterdam")
	assert.Equal(t, false, today(time.Date(2019, 2, 18, 22, 30, 0, 0, time.UTC)), "23:30 on the 18th in Amsterdam: tomorrow")
	assert.Equal(t, true, today(time.Date(2019, 2, 19, 22, 30, 0, 0, time.UTC)), "inside the window")
	assert.Equal(t, false, today(time.Date(2019, 2, 19, 23, 0, 0, 0, time.UTC)), "ended")
	assert.Equal(t, false, DeliveryVariables(nil, "out_for_delivery", time.Date(2019, 2, 19, 12, 0, 0, 0, time.UTC), locale.English)["delivery_today"], "no window: no day promised")
}
