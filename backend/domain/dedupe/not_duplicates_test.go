package dedupe_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

func TestPairOf_IsTheSameEitherWayRound(t *testing.T) {
	assert.Equal(t, dedupe.Pair{A: "a", B: "b"}, dedupe.PairOf("b", "a"))
	assert.Equal(t, dedupe.PairOf("a", "b"), dedupe.PairOf("b", "a"))
}

func TestNotDuplicates_Has(t *testing.T) {
	n := dedupe.NotDuplicates{dedupe.PairOf("x", "y"): true}

	assert.True(t, n.Has("y", "x"))
	assert.False(t, n.Has("x", "z"))
	assert.False(t, dedupe.NotDuplicates(nil).Has("x", "y"))
}
