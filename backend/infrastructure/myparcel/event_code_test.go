package myparcel_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/myparcel"
)

// #406: the carrier's own code for the current event (the top-level
// `code`, not repeated in `history`) tells DPD's "Onderweg" (05, the
// evening of collection) from "Onderweg voor uitlevering" (03), both at
// status 5. A number, a missing or an odd code is never an error.
func TestClient_GetTrackTrace_readsTheCarrierEventCode(t *testing.T) {
	for name, tc := range map[string]struct{ extra, want string }{
		"dpd":     {`,"code":"03","description":"Onderweg voor uitlevering"`, "03"},
		"postnl":  {`,"code":"J05"`, "J05"},
		"number":  {`,"code":3`, "3"},
		"missing": {``, ""},
		"null":    {`,"code":null`, ""},
		"object":  {`,"code":{"x":1}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			result, _ := getTrackTrace(t, tc.extra)
			assert.Equal(t, tc.want, result.CarrierEventCode)
			assert.Equal(t, "distribution", result.StatusMain)
		})
	}
}

func TestCarrierAdapter_GetTrackTrace_passesTheEventCodeOn(t *testing.T) {
	var queries []string
	srv := trackTraceServer(t, `,"code":"03"`, &queries)
	defer srv.Close()
	adapter := myparcel.NewCarrierAdapter(myparcel.NewAdapter(myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL})))

	result, err := adapter.GetTrackTrace(context.Background(), "123")

	require.NoError(t, err)
	assert.Equal(t, "03", result.CarrierEventCode)
}
