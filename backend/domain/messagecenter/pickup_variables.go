package messagecenter

import "github.com/adirkuhn/commerceos/domain/tracking"

// PickupVariables are "Ready at the pickup point"'s pickup_name,
// pickup_address and pickup_map_url (#407): where the parcel waits, as
// its carrier named it. All empty when unknown or stage is another one,
// so a message shows them only inside {{#pickup_name}}.
func PickupVariables(p *tracking.Address, stage string) map[string]any {
	out := map[string]any{"pickup_name": "", "pickup_address": "", "pickup_map_url": ""}
	if p == nil || stage != "pickup_ready" {
		return out
	}
	out["pickup_name"], out["pickup_address"], out["pickup_map_url"] = p.Name, p.Line(), p.MapURL()
	return out
}
