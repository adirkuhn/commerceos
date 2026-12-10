package deliveries

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestColdChain_MatchesTheCategoryAndEverythingBelowIt(t *testing.T) {
	settings := NewSettings("t", nil, []string{"frozen"})
	parents := map[string]string{"frozen-bread": "frozen", "frozen-bread-rolls": "frozen-bread", "dry": "food"}
	cc := NewColdChain(&settings, parents)

	assert.True(t, cc.Includes("frozen"))
	assert.True(t, cc.Includes("frozen-bread"))
	assert.True(t, cc.Includes("frozen-bread-rolls"))
	assert.False(t, cc.Includes("dry"))
	assert.False(t, cc.Includes(""))
}

func TestColdChain_NothingConfiguredMarksNothing(t *testing.T) {
	cc := NewColdChain(nil, map[string]string{"a": "b"})

	assert.False(t, cc.Includes("a"))
}

func TestColdChain_ACycleInTheTreeDoesNotLoop(t *testing.T) {
	settings := NewSettings("t", nil, []string{"frozen"})
	cc := NewColdChain(&settings, map[string]string{"a": "b", "b": "a"})

	assert.False(t, cc.Includes("a"))
}
