package lookups_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func TestDefaultSettings_AreOff(t *testing.T) {
	s := lookups.DefaultSettings("t1")
	assert.False(t, s.VIESEnabled)
	assert.False(t, s.KVKEnabled)
	assert.Equal(t, lookups.KVKProduction, s.KVKEnvironment)
	assert.False(t, s.KVKReady())
}

func TestSettings_Update(t *testing.T) {
	s := lookups.DefaultSettings("t1")
	require.NoError(t, s.Update(true, true, lookups.KVKTest, now))
	assert.True(t, s.VIESEnabled)
	assert.True(t, s.KVKEnabled)
	assert.Equal(t, lookups.KVKTest, s.KVKEnvironment)
	assert.Equal(t, now, s.UpdatedAt)

	assert.ErrorIs(t, s.Update(true, true, "staging", now), lookups.ErrKVKEnvironment)
}

func TestSettings_KVKKey(t *testing.T) {
	s := lookups.DefaultSettings("t1")
	require.NoError(t, s.Update(false, true, lookups.KVKProduction, now))
	assert.False(t, s.KVKReady(), "on without a key is not ready")

	s.SetKVKKey("sealed", now)
	assert.True(t, s.KVKReady())
	require.NotNil(t, s.KVKKeySetAt)

	s.RemoveKVKKey(now)
	assert.False(t, s.KVKReady())
	assert.Nil(t, s.KVKKeySetAt)
	assert.Empty(t, s.KVKKeyEncrypted)
}

func TestCheckKVKKey(t *testing.T) {
	for _, ok := range []string{"l7xxabcdef0123456789abcdef0123456789", "Ab-12_xY.z9"} {
		k, err := lookups.CheckKVKKey("  " + ok + "\n")
		require.NoError(t, err, ok)
		assert.Equal(t, ok, k)
	}
	for _, bad := range []string{"", "short", "has space inside the key", "ключ-ключ-ключ", string(make([]byte, 300))} {
		_, err := lookups.CheckKVKKey(bad)
		assert.ErrorIs(t, err, lookups.ErrKVKKeyInvalid, "%q", bad)
	}
}

func TestKVKKeyFingerprint_IsStableAndShort(t *testing.T) {
	a := lookups.KVKKeyFingerprint("l7xxabcdef0123456789abcdef0123456789")
	assert.Equal(t, a, lookups.KVKKeyFingerprint("l7xxabcdef0123456789abcdef0123456789"))
	assert.NotEqual(t, a, lookups.KVKKeyFingerprint("l7xxabcdef0123456789abcdef0123456780"))
	assert.Regexp(t, `^([0-9a-f]{2}:){7}[0-9a-f]{2}$`, a)
	assert.NotContains(t, a, "abcdef0123")
}

func TestSettings_KVKSource(t *testing.T) {
	s := lookups.DefaultSettings("t1")
	assert.False(t, s.KVKWebsiteEnabled, "the website search is off by default")
	assert.Equal(t, lookups.KVKSourceNone, s.KVKSource())

	s.SetKVKWebsite(true, now)
	assert.True(t, s.KVKWebsiteEnabled)
	assert.Equal(t, now, s.UpdatedAt)
	assert.Equal(t, lookups.KVKSourceWebsite, s.KVKSource(), "no official API: the website search")

	require.NoError(t, s.Update(false, true, lookups.KVKProduction, now))
	assert.Equal(t, lookups.KVKSourceWebsite, s.KVKSource(), "the API on without a key is not ready yet")

	s.SetKVKKey("sealed", now)
	assert.Equal(t, lookups.KVKSourceAPI, s.KVKSource(), "the official API comes first when ready")

	s.SetKVKWebsite(false, now)
	assert.Equal(t, lookups.KVKSourceAPI, s.KVKSource())

	s.RemoveKVKKey(now)
	assert.Equal(t, lookups.KVKSourceNone, s.KVKSource())
}
