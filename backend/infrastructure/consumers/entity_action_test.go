package consumers_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
)

func entityActionMsg(t *testing.T, subject, eventID, entityID string) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{Base: events.Base{EventID: eventID, OccurredAt: time.Now()}, TenantID: "tenant-1", EntityID: entityID})
	require.NoError(t, err)
	return &nats.Msg{Subject: subject, Data: payload}
}
