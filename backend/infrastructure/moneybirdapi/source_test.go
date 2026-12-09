package moneybirdapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
