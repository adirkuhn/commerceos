package statements_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/statements"
)

func TestCheckColumns(t *testing.T) {
	assert.ErrorIs(t, statements.CheckColumns(0), statements.ErrNoColumns)
	assert.NoError(t, statements.CheckColumns(1))
	assert.NoError(t, statements.CheckColumns(statements.MaxColumns))
	assert.ErrorIs(t, statements.CheckColumns(statements.MaxColumns+1), statements.ErrTooManyColumns)
}

func TestPairRanges(t *testing.T) {
	got, err := statements.PairRanges([]time.Time{on("2026-01-01"), on("2025-01-01")}, []time.Time{on("2026-03-31"), on("2025-03-31")})
	require.NoError(t, err)
	assert.Equal(t, []statements.Range{rng("2026-01-01", "2026-03-31"), rng("2025-01-01", "2025-03-31")}, got, "in the order given")

	_, err = statements.PairRanges([]time.Time{on("2026-01-01")}, nil)
	assert.ErrorIs(t, err, statements.ErrRangesUnpaired)
	_, err = statements.PairRanges([]time.Time{on("2026-02-01")}, []time.Time{on("2026-01-01")})
	assert.ErrorIs(t, err, statements.ErrRangeOrder)
	_, err = statements.PairRanges(nil, nil)
	assert.ErrorIs(t, err, statements.ErrNoColumns)
}
