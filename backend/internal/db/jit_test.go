package db

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnConfig_turnsJITOff(t *testing.T) {
	for _, dsn := range []string{
		"host=localhost user=app dbname=commerceos sslmode=disable",
		"postgres://app@localhost/commerceos?sslmode=disable",
	} {
		cfg, err := connConfig(dsn)
		require.NoError(t, err, dsn)
		assert.Equal(t, "off", cfg.RuntimeParams["jit"], dsn)
	}
}

func TestConnConfig_keepsTheDSNsOwnJIT(t *testing.T) {
	for _, dsn := range []string{
		"host=localhost user=app dbname=commerceos sslmode=disable jit=on",
		"postgres://app@localhost/commerceos?sslmode=disable&jit=on",
	} {
		cfg, err := connConfig(dsn)
		require.NoError(t, err, dsn)
		assert.Equal(t, "on", cfg.RuntimeParams["jit"], dsn)
	}
}

func TestConnConfig_badDSN(t *testing.T) {
	_, err := connConfig("postgres://%zz")
	require.Error(t, err)
}
