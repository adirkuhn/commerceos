package repositories

import (
	"context"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ownTenant narrows a read to the tenant in ctx by its indexed tenant_id.
// RLS already hides other tenants' rows, but its policy (a bypass check
// OR the tenant) keeps the planner off the tenant_id index, so a read on
// a hot path names the tenant too. A super-admin (cross-tenant) ctx is
// left as it is.
func ownTenant(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if id := tenant.IDFromContext(ctx); id != "" && !tenant.IsSuperAdmin(ctx) {
		return tx.Where("tenant_id = ?", id)
	}
	return tx
}
