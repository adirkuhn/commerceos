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

var empty = map[string]any{"delivery_date": "", "delivery_from": "", "delivery_until": ""}

func TestDeliveryVariables(t *testing.T) {
	w := window(t)
	morning := time.Date(2019, 2, 19, 8, 0, 0, 0, time.UTC)
	dayBefore := time.Date(2019, 2, 18, 12, 0, 0, 0, time.UTC)

	assert.Equal(t, map[string]any{"delivery_date": "", "delivery_from": "17:15", "delivery_until": "19:45"},
		DeliveryVariables(w, "out_for_delivery", morning, locale.English), "today: only the times")
	assert.Equal(t, map[string]any{"delivery_date": "dinsdag 19 februari", "delivery_from": "17:15", "delivery_until": "19:45"},
		DeliveryVariables(w, "with_carrier", dayBefore, locale.Dutch))

	assert.Equal(t, empty, DeliveryVariables(nil, "out_for_delivery", morning, locale.English), "unknown")
	assert.Equal(t, empty, DeliveryVariables(w, "out_for_delivery", time.Date(2019, 2, 19, 19, 0, 0, 0, time.UTC), locale.English), "ended")
	for _, stage := range []string{"delivered", "problem", "pickup_ready", "label_created", ""} {
		assert.Equal(t, empty, DeliveryVariables(w, stage, morning, locale.English), "never in %q", stage)
	}
}
