package tenant_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestUserIDFromContext(t *testing.T) {
	ctx := tenant.WithUserID(context.Background(), "user-1")
	assert.Equal(t, "user-1", tenant.UserIDFromContext(ctx))
	assert.Equal(t, "", tenant.UserIDFromContext(context.Background()), "scheduler / consumer: no user")
}

// #231: the role guard marks a request it let through only by a rule that
// includes the route; the use case then lets it change only the caller's
// own records.
func TestOwnRecordsOnly(t *testing.T) {
	assert.False(t, tenant.OwnRecordsOnly(context.Background()), "own rule, owner, admin, system: any record")
	assert.True(t, tenant.OwnRecordsOnly(tenant.WithOwnRecordsOnly(context.Background())))
}
