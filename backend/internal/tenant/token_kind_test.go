package tenant_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestTokenKind_roundtripAndPersonalSignIn(t *testing.T) {
	assert.Equal(t, tenant.TokenKind(""), tenant.TokenKindFromContext(context.Background()))
	assert.True(t, tenant.IsPersonalSignIn(context.Background()), "an lm2 token carries no kind")
	for _, k := range []tenant.TokenKind{tenant.TokenKindScanner, tenant.TokenKindDevice, "foo"} {
		ctx := tenant.WithTokenKind(context.Background(), k)
		assert.Equal(t, k, tenant.TokenKindFromContext(ctx))
		assert.False(t, tenant.IsPersonalSignIn(ctx), "fails closed for %q", k)
	}
	assert.Equal(t, tenant.TokenKind("scanner"), tenant.TokenKindScanner)
	assert.Equal(t, tenant.TokenKind("device"), tenant.TokenKindDevice)
}
