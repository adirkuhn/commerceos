package bulk_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bulk"
)

func TestIDs_TrimsAndDropsRepeats(t *testing.T) {
	got, err := bulk.IDs([]string{" a ", "b", "a", ""})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got)
}

func TestIDs_Refused(t *testing.T) {
	_, err := bulk.IDs([]string{" "})
	assert.ErrorIs(t, err, bulk.ErrEmpty)

	many := make([]string, bulk.Max+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	_, err = bulk.IDs(many)
	assert.ErrorIs(t, err, bulk.ErrTooMany)
}

func TestEach_KeepsEveryOutcome(t *testing.T) {
	out, err := bulk.Each([]string{"a", "b", "c"}, func(id string) error {
		switch id {
		case "b":
			return bulk.ErrNoEmail
		case "c":
			return errors.New("disk on fire")
		}
		return nil
	})

	require.NoError(t, err)
	require.Len(t, out, 3)
	assert.True(t, out[0].OK())
	assert.Equal(t, "", out[0].Code())
	assert.Equal(t, "BULK_NO_EMAIL", out[1].Code())
	assert.Equal(t, "INTERNAL", out[2].Code())
	assert.Equal(t, "c", out[2].ID)
}

func TestEach_RefusesAnEmptySelection(t *testing.T) {
	_, err := bulk.Each(nil, func(string) error { return nil })
	assert.ErrorIs(t, err, bulk.ErrEmpty)
}
