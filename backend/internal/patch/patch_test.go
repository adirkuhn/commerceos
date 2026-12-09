package patch_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/patch"
)

func TestField_leftOutKeeps(t *testing.T) {
	saved := "kept"
	patch.Field[string]{}.Apply(&saved)
	assert.Equal(t, "kept", saved)
	assert.Equal(t, 3, patch.Field[int]{}.Or(3))
}

func TestField_setReplaces(t *testing.T) {
	saved := "old"
	patch.Of("new").Apply(&saved)
	assert.Equal(t, "new", saved)
	assert.Equal(t, 7, patch.Of(7).Or(3))
}

func TestField_explicitNullClearsAPointer(t *testing.T) {
	days := 30
	saved := &days
	patch.Of[*int](nil).Apply(&saved)
	assert.Nil(t, saved)
}

func TestKeys_tellsLeftOutFromNull(t *testing.T) {
	keys, err := patch.Keys([]byte(`{"name":"x","lead_time_days":null}`))
	require.NoError(t, err)

	var days *int
	assert.True(t, patch.From(keys, "lead_time_days", days).Set)
	assert.Nil(t, patch.From(keys, "lead_time_days", days).Value)
	assert.False(t, patch.From(keys, "email", "").Set)
	assert.True(t, patch.From(keys, "name", "x").Set)
}

func TestKeys_refusesANonObject(t *testing.T) {
	_, err := patch.Keys([]byte(`[1]`))
	require.Error(t, err)
	_, err = patch.Keys([]byte(`null`))
	require.Error(t, err)
}
