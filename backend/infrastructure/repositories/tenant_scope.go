package repositories

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ownTenant narrows a read to the tenant in ctx by its indexed tenant_id.
// RLS already hides other tenants' rows, but its policy (a bypass check
// OR the tenant) keeps the planner off the tenant_id index, so a read on
// a hot path names the tenant too. The column is qualified by the
// query's own table, so a join can't make it ambiguous. A super-admin
// (cross-tenant) ctx is left as it is.
func ownTenant(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if id := tenant.IDFromContext(ctx); id != "" && !tenant.IsSuperAdmin(ctx) {
		return tx.Where(clause.Eq{Column: clause.Column{Table: clause.CurrentTable, Name: "tenant_id"}, Value: id})
	}
	return tx
}
