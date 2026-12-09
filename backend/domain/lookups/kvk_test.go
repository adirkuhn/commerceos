package lookups_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

func TestParseKVKQuery(t *testing.T) {
	q, err := lookups.ParseKVKQuery(" 1234 5678 ")
	require.NoError(t, err)
	assert.Equal(t, lookups.KVKQuery{KVKNumber: "12345678"}, q)

	q, err = lookups.ParseKVKQuery("  Example   Shop ")
	require.NoError(t, err)
	assert.Equal(t, lookups.KVKQuery{Name: "Example Shop"}, q)

	for _, bad := range []string{"", " a ", string(make([]rune, 101))} {
		_, err := lookups.ParseKVKQuery(bad)
		assert.ErrorIs(t, err, lookups.ErrKVKQueryInvalid, "%q", bad)
	}
}

func TestCheckKVKNumbers(t *testing.T) {
	assert.NoError(t, lookups.CheckKVKNumber("12345678"))
	assert.ErrorIs(t, lookups.CheckKVKNumber("1234567"), lookups.ErrKVKNumberInvalid)
	assert.ErrorIs(t, lookups.CheckKVKNumber("1234567a"), lookups.ErrKVKNumberInvalid)
	assert.NoError(t, lookups.CheckEstablishmentNumber(""))
	assert.NoError(t, lookups.CheckEstablishmentNumber("000012345678"))
	assert.ErrorIs(t, lookups.CheckEstablishmentNumber("12345"), lookups.ErrKVKNumberInvalid)
}

func TestSplitHouseNumber(t *testing.T) {
	a := lookups.KVKAddress{HouseNumber: "12", HouseLetter: "a", Addition: "2"}
	assert.Equal(t, "12a-2", a.FullHouseNumber())
	assert.Equal(t, "12", lookups.KVKAddress{HouseNumber: "12"}.FullHouseNumber())
	assert.Equal(t, "", lookups.KVKAddress{}.FullHouseNumber())
}
