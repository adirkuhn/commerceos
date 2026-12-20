package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/callgraph/vta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

// TestAdminCheckScan_fixture (#247): the scan sees the checks inside a
// function handed to tenant.WithTenant, only for the use case that hands
// it over, and a tenant.IsSuperAdmin marked scope-only is no check.
// testdata/adminscan holds the use cases; the API has none of these
// shapes today, so they can't be shown on the real router.
func TestAdminCheckScan_fixture(t *testing.T) {
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadSyntax}, "./testdata/adminscan", modulePath+"internal/tenant")
	require.NoError(t, err)
	require.Zero(t, packages.PrintErrors(pkgs), "the fixture loads")
	prog, ssaPkgs := ssautil.Packages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	graph := vta.CallGraph(ssautil.AllFunctions(prog), nil)

	var fixture *ssa.Package
	for _, p := range ssaPkgs {
		if p != nil && p.Pkg.Name() == "adminscan" {
			fixture = p
		}
	}
	require.NotNil(t, fixture)
	reaches := func(name string) string {
		f := fixture.Func(name)
		require.NotNil(t, f, name)
		path := reachesAdminCheckIn(graph, prog.Fset, f)
		if path == nil {
			return ""
		}
		return path[len(path)-1]
	}

	assert.Equal(t, "internal/tenant.IsTenantAdmin", reaches("AdminInsideWithTenant"), "a check inside WithTenant's function")
	assert.Equal(t, "internal/tenant.IsTenantOwner", reaches("OwnerInsideNestedLiteral"), "a check in a literal inside it")
	assert.Equal(t, "internal/tenant.IsSuperAdmin", reaches("SuperAdminInsideWithTenant"), "a super-admin check inside it")
	assert.Empty(t, reaches("OpenInsideWithTenant"), "another use case's checks don't count")

	assert.Empty(t, reaches("ScopeOnly"), "marked scope-only on the line above")
	assert.Empty(t, reaches("ScopeOnlySameLine"), "marked scope-only on the same line")
	assert.Equal(t, "internal/tenant.IsSuperAdmin", reaches("SuperAdminUnmarked"), "unmarked, it is a check")
}
