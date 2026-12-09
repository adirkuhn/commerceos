package consumers

import (
	"encoding/json"

	"github.com/adirkuhn/commerceos/domain/events"
)

// decodeEntityAction reads the tenant, event id and entity id off an
// events.EntityAction payload.
func decodeEntityAction(data []byte) (string, string, string, error) {
	var e events.EntityAction
	err := json.Unmarshal(data, &e)
	return e.TenantID, e.EventID, e.EntityID, err
}
