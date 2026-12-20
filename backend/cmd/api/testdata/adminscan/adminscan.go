// Package adminscan is a fixture for the admin-check scan's own tests
// (admin_check_scan_test.go): use cases whose checks sit where the scan
// must, or must not, find them. It is not part of the API.
package adminscan

import (
	"context"
	"errors"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

var errRefused = errors.New("refused")

// AdminInsideWithTenant checks for an owner or admin inside the function
// it hands to tenant.WithTenant.
func AdminInsideWithTenant(ctx context.Context) error {
	return tenant.WithTenant(ctx, nil, func(ctx context.Context) error {
		if !tenant.IsTenantAdmin(ctx) {
			return errRefused
		}
		return nil
	})
}

// OwnerInsideNestedLiteral checks for an owner in a literal inside the
// literal it hands to tenant.WithTenant.
func OwnerInsideNestedLiteral(ctx context.Context) error {
	return tenant.WithTenant(ctx, nil, func(ctx context.Context) error {
		check := func() bool { return tenant.IsTenantOwner(ctx) }
		if !check() {
			return errRefused
		}
		return nil
	})
}

// SuperAdminInsideWithTenant turns away everyone but the super admin,
// inside tenant.WithTenant.
func SuperAdminInsideWithTenant(ctx context.Context) error {
	return tenant.WithTenant(ctx, nil, func(ctx context.Context) error {
		if !tenant.IsSuperAdmin(ctx) {
			return errRefused
		}
		return nil
	})
}

// OpenInsideWithTenant checks no one: another use case's literal with a
// check must not count for it.
func OpenInsideWithTenant(ctx context.Context) error {
	return tenant.WithTenant(ctx, nil, func(ctx context.Context) error {
		return nil
	})
}

// ScopeOnly asks for the super admin only to widen what it reads.
func ScopeOnly(ctx context.Context) ([]string, error) {
	// adminscan:scope-only -- a super admin sees every tenant's rows
	everyTenant := tenant.IsSuperAdmin(ctx)
	if everyTenant {
		return []string{"all"}, nil
	}
	return []string{"own"}, nil
}

// ScopeOnlySameLine is ScopeOnly with the marker on the call's line.
func ScopeOnlySameLine(ctx context.Context) bool {
	return tenant.IsSuperAdmin(ctx) // adminscan:scope-only -- widens the listing only
}

// SuperAdminUnmarked is the same call without the marker: a check.
func SuperAdminUnmarked(ctx context.Context) ([]string, error) {
	if !tenant.IsSuperAdmin(ctx) {
		return nil, errRefused
	}
	return []string{"all"}, nil
}
