package messagecenter

import (
	"context"
	"time"
)

// SetupRepository remembers that a tenant was given the default templates
// and rules, so defaults the tenant deletes later don't come back.
type SetupRepository interface {
	// Claim records the tenant in ctx as seeded and reports whether this
	// call did it -- false when it already was, also when a concurrent
	// transaction claimed it first, so only one caller seeds.
	Claim(ctx context.Context, at time.Time) (bool, error)
	// ListUnseededTenants lists tenants (across RLS -- needs a super-admin
	// context) that have not been given the defaults yet.
	ListUnseededTenants(ctx context.Context) ([]string, error)
	// SeededDefaults lists the default keys (DefaultTemplate.Key) the
	// tenant in ctx was given or passed over once -- never given again.
	SeededDefaults(ctx context.Context) ([]string, error)
	// ClaimDefault records key as given to the tenant in ctx and reports
	// whether this call did it (false when it was before, also when a
	// concurrent transaction did it first).
	ClaimDefault(ctx context.Context, key string, at time.Time) (bool, error)
	// ListTenantsMissingDefaults lists tenants (across RLS -- needs a
	// super-admin context) not yet given every one of keys, unseeded
	// tenants included.
	ListTenantsMissingDefaults(ctx context.Context, keys []string) ([]string, error)
}

// DefaultKeys is every built-in default's key.
func DefaultKeys() []string {
	defaults := DefaultTemplates("")
	out := make([]string, len(defaults))
	for i, d := range defaults {
		out[i] = d.Key
	}
	return out
}
