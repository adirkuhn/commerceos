package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/tracking"
)

func TestPickupVariables(t *testing.T) {
	p := &tracking.Address{Name: "Corner shop", Street: "Main street", Number: "12", PostalCode: "1234 AB", City: "ENSCHEDE"}
	none := map[string]any{"pickup_name": "", "pickup_address": "", "pickup_map_url": ""}

	got := PickupVariables(p, "pickup_ready")
	assert.Equal(t, "Corner shop", got["pickup_name"])
	assert.Equal(t, "Main street 12, 1234 AB ENSCHEDE", got["pickup_address"])
	assert.Contains(t, got["pickup_map_url"], "https://www.google.com/maps/search/")

	assert.Equal(t, none, PickupVariables(nil, "pickup_ready"), "unknown")
	assert.Equal(t, none, PickupVariables(p, "delivered"), "only at the pickup point")
}
