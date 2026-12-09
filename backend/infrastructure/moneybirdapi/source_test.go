package moneybirdapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// An import works in runs seconds apart: each run must count against the
// requests the runs before it sent, so they share the token's client.
func TestSourceOpen_SharesTheRateLimitAcrossRuns(t *testing.T) {
	s := Source{BaseURL: "http://stand-in.example.com/api/v2"}
	first, again, other := s.Open("token-a"), s.Open("token-a"), s.Open("token-b")
	assert.Same(t, first.(reader).c, again.(reader).c)
	assert.NotSame(t, first.(reader).c, other.(reader).c)
	assert.NotSame(t, first.(reader).c, Source{BaseURL: "http://elsewhere.example.com"}.Open("token-a").(reader).c)
}

func TestReaderSyncIDsIn_asksForThePeriod(t *testing.T) {
	c, _ := fake(t, map[string]http.HandlerFunc{
		"GET /api/v2/7/financial_mutations/synchronization.json": func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "period:201801..202712", r.URL.Query().Get("filter"))
			_, _ = w.Write([]byte(`[{"id":"5","version":1}]`))
		},
	})
	got, err := reader{c: c}.SyncIDsIn(context.Background(), "7", "financial_mutations", "201801..202712")
	assert.NoError(t, err)
	assert.Equal(t, []mbimport.Version{{ID: "5", Version: 1}}, got)
}
