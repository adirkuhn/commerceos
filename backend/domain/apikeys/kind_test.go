package apikeys_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/apikeys"
)

func TestParseKind(t *testing.T) {
	for in, want := range map[string]apikeys.Kind{"": apikeys.KindStorefront, "storefront": apikeys.KindStorefront, "server": apikeys.KindServer} {
		got, err := apikeys.ParseKind(in)
		assert.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := apikeys.ParseKind("admin")
	assert.ErrorIs(t, err, apikeys.ErrInvalidKind)
}
