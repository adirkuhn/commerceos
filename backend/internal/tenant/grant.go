package tenant

import "context"

const ownRecordsOnlyKey contextKey = "own_records_only"

// WithOwnRecordsOnly marks a request the role guard let through only by a
// rule that includes the route (middleware.RouteAccess.Includes, #222)
// and not by the route's own rule: the caller may change there only the
// records they made themselves (#231). Set by middleware.RoleGuard.
func WithOwnRecordsOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownRecordsOnlyKey, true)
}

// OwnRecordsOnly: the caller may change only records they made (see
// WithOwnRecordsOnly). False for owners, admins, holders of the route's
// own rule and the system.
func OwnRecordsOnly(ctx context.Context) bool {
	v, _ := ctx.Value(ownRecordsOnlyKey).(bool)
	return v
}
