package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// routeChains is every route's handler chain ("METHOD /path" -> its
// middleware and handler), read from gin's route trees. gin keeps them
// unexported and only a test reads them: a gin upgrade that renames the
// fields fails here, not in production.
func routeChains(t *testing.T, e *gin.Engine) map[string]gin.HandlersChain {
	t.Helper()
	field := func(v reflect.Value, name string) reflect.Value {
		f := v.FieldByName(name)
		require.True(t, f.IsValid(), "gin's route tree has no field %q any more: update routeChains", name)
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	}
	out := map[string]gin.HandlersChain{}
	trees := field(reflect.ValueOf(e).Elem(), "trees")
	for i := 0; i < trees.Len(); i++ {
		method := field(trees.Index(i), "method").String()
		var walk func(n reflect.Value)
		walk = func(n reflect.Value) {
			if n.IsNil() {
				return
			}
			n = n.Elem()
			if hs := field(n, "handlers").Interface().(gin.HandlersChain); len(hs) > 0 {
				out[middleware.RouteKey(method, field(n, "fullPath").String())] = hs
			}
			children := field(n, "children")
			for j := 0; j < children.Len(); j++ {
				walk(children.Index(j))
			}
		}
		walk(field(trees.Index(i), "root"))
	}
	require.NotEmpty(t, out)
	return out
}

// roleGatedWrites is every write route behind a fixed role gate
// (middleware.RequireRole / RequireRoleForWrites in its chain) that turns
// a customer_user away: no rule gets past it. Each gate is run on its own
// with a customer_user's claims, so a gate that lets them through (the
// staff handover routes) does not count.
func roleGatedWrites(t *testing.T, e *gin.Engine) map[string]bool {
	t.Helper()
	return gatedWritesFor(t, e, middleware.RoleCustomerUser)
}

// superAdminGatedWrites is every write route behind a fixed role gate
// that turns away the shop's owner too: RequireRole(RoleSuperAdmin).
func superAdminGatedWrites(t *testing.T, e *gin.Engine) map[string]bool {
	t.Helper()
	return gatedWritesFor(t, e, middleware.RoleCustomerOwner)
}

// gatedWritesFor: the write routes a fixed role gate in their chain turns
// role away at.
func gatedWritesFor(t *testing.T, e *gin.Engine, role middleware.Role) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	signIn := middleware.JWT([]byte(routeTestSecret))
	user := roleToken(t, role)
	for key, chain := range routeChains(t, e) {
		method, _, _ := strings.Cut(key, " ")
		if !isWrite(method) {
			continue
		}
		for _, h := range chain[:len(chain)-1] {
			// RequireRole's closure, inlined or not: "...RequireRole.func1",
			// "...RequireRoleForWrites.func1".
			if !strings.Contains(runtime.FuncForPC(reflect.ValueOf(h).Pointer()).Name(), ".RequireRole") {
				continue
			}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(method, "/", nil)
			c.Request.Header.Set("Authorization", "Bearer "+user)
			signIn(c)
			require.False(t, c.IsAborted(), "the %s token is refused", role)
			h(c)
			if c.IsAborted() && w.Code == http.StatusForbidden {
				out[key] = true
			}
		}
	}
	return out
}

// ownerOnlyWrites: the registered write routes routeAccess.OwnerOnly or
// SuperAdminOnly names.
func ownerOnlyWrites(t *testing.T, e *gin.Engine) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, rt := range e.Routes() {
		if isWrite(rt.Method) && routeAccess.IsOwnerOnly(rt.Method, rt.Path) {
			out[middleware.RouteKey(rt.Method, rt.Path)] = true
		}
	}
	return out
}

// isSuperAdminOnly: routeAccess.SuperAdminOnly names the route key.
func isSuperAdminOnly(key string) bool {
	method, path, _ := strings.Cut(key, " ")
	return routeAccess.IsSuperAdminOnly(method, path)
}

// TestOwnerOnlyIsEveryFixedRoleGate: routeAccess.OwnerOnly names exactly
// the writes only owners and admins can make: behind a fixed owner/admin
// role gate in the route's chain, or an admin check (tenant.IsTenantAdmin,
// ...) its handler or a use case it calls reaches (read from the call
// graph). A new owner-only group or use case left out would put its rules
// on the Users page, where they would grant nothing; a route listed that
// nothing guards would hide a rule that works.
//
// Routes only the platform's super admin may make (RequireRole(RoleSuperAdmin),
// or tenant.IsSuperAdmin in the handler or use case) go in
// routeAccess.SuperAdminOnly instead, and only those (#244).
func TestOwnerOnlyIsEveryFixedRoleGate(t *testing.T) {
	r := testRouter(t)
	gated := roleGatedWrites(t, r)
	super := superAdminGatedWrites(t, r)
	checked := adminCheckedWrites(t, r)
	declared := ownerOnlyWrites(t, r)
	for key := range gated {
		assert.True(t, declared[key], "%s is behind a fixed owner/admin role gate: list it in routeAccess.OwnerOnly so its rule is not offered", key)
	}
	for key, calls := range checked {
		gated[key] = true
		if calls[len(calls)-1] == shortName(scan.named[superAdminCheck]) {
			super[key] = true
		}
		assert.True(t, declared[key], "%s turns away anyone but owners and admins in its handler or use case (%s): list it in routeAccess.OwnerOnly so its rule is not offered", key, strings.Join(calls, " -> "))
	}
	ownerList := middleware.RouteAccess{OwnerOnly: routeAccess.OwnerOnly}
	for key := range declared {
		assert.True(t, gated[key], "%s is in routeAccess.OwnerOnly (or SuperAdminOnly) but neither a fixed role gate nor an admin check guards it", key)
		method, path, _ := strings.Cut(key, " ")
		assert.False(t, ownerList.IsOwnerOnly(method, path) && isSuperAdminOnly(key), "%s is in both routeAccess.OwnerOnly and SuperAdminOnly: one list only", key)
		if super[key] {
			assert.True(t, isSuperAdminOnly(key), "%s is for the platform's super admin only (RequireRole(RoleSuperAdmin) or tenant.IsSuperAdmin): list it in routeAccess.SuperAdminOnly, not OwnerOnly", key)
		} else {
			assert.False(t, isSuperAdminOnly(key), "%s is in routeAccess.SuperAdminOnly, but owners and admins may make it", key)
		}
	}
	for _, list := range []struct {
		name    string
		entries []string
		access  func(entry string) middleware.RouteAccess
	}{
		{"OwnerOnly", routeAccess.OwnerOnly, func(e string) middleware.RouteAccess { return middleware.RouteAccess{OwnerOnly: []string{e}} }},
		{"SuperAdminOnly", routeAccess.SuperAdminOnly, func(e string) middleware.RouteAccess { return middleware.RouteAccess{SuperAdminOnly: []string{e}} }},
	} {
		for _, entry := range list.entries {
			matched := false
			for key := range declared {
				method, path, _ := strings.Cut(key, " ")
				if list.access(entry).IsOwnerOnly(method, path) {
					matched = true
					break
				}
			}
			assert.True(t, matched, "routeAccess.%s entry %q names no write route", list.name, entry)
		}
	}
}

// The check above catches a new owner-only group: its routes are found
// by their gate.
func TestRoleGatedWrites_findsANewOwnerOnlyGroup(t *testing.T) {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin))
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	g.GET("/new-area", ok)
	g.POST("/new-area", ok)
	staff := r.Group("/api/v1")
	staff.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerUser))
	staff.POST("/staff-area", ok)
	r.POST("/api/v1/open-area", ok)

	assert.Equal(t, map[string]bool{"POST /api/v1/new-area": true}, roleGatedWrites(t, r))
}

// permissionRules is what GET /iam/permission-rules answers an owner: the
// rules offered, and those left out as owner-only.
func permissionRules(t *testing.T, r *gin.Engine) ([]iamDomain.RuleInfo, []iamDomain.Rule) {
	t.Helper()
	w := send(r, http.MethodGet, "/api/v1/iam/permission-rules", roleToken(t, middleware.RoleCustomerOwner))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			Rules []struct {
				Rule   iamDomain.Rule `json:"rule"`
				Routes []string       `json:"routes"`
			} `json:"rules"`
			OwnerOnly []iamDomain.Rule `json:"owner_only"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	out := make([]iamDomain.RuleInfo, len(body.Data.Rules))
	for i, r := range body.Data.Rules {
		out[i] = iamDomain.RuleInfo{Rule: r.Rule, Routes: r.Routes}
	}
	return out, body.Data.OwnerOnly
}

// TestPermissionRulesOfferNoOwnerOnlyRoute (#231 follow-up): GET
// /iam/permission-rules offers exactly the rules of the snapshot
// (route_rules.golden) less the routes only owners and admins can make
// (a fixed role gate, or an admin check in the handler or use case) -- a
// rule there would grant nothing -- plus the use cases' own rules. The
// rules left out are listed as owner-only, so the Users page can tell an
// old grant of one apart from a rule nothing checks any more.
func TestPermissionRulesOfferNoOwnerOnlyRoute(t *testing.T) {
	r := testRouter(t)
	gated := ownerOnlyGated(t, r)
	want := map[iamDomain.Rule][]string{}
	all := map[iamDomain.Rule]bool{}
	for _, line := range strings.Split(strings.TrimSpace(readFile(t, routeRulesGolden)), "\n") {
		route, rule, _ := strings.Cut(line, " -> ")
		if !strings.Contains(rule, ".") {
			continue // staff, read, public
		}
		rule, also, hasAlso := strings.Cut(rule, " (also ")
		key, _, _ := strings.Cut(route, " (")
		all[iamDomain.Rule(rule)] = true
		if hasAlso {
			for _, incl := range strings.Split(strings.TrimSuffix(also, ")"), ", ") {
				if incl != ownRecordsOnly {
					all[iamDomain.Rule(incl)] = true
				}
			}
		}
		if gated[key] {
			continue
		}
		want[iamDomain.Rule(rule)] = append(want[iamDomain.Rule(rule)], route)
		if hasAlso {
			for _, incl := range strings.Split(strings.TrimSuffix(also, ")"), ", ") {
				if incl != ownRecordsOnly {
					want[iamDomain.Rule(incl)] = append(want[iamDomain.Rule(incl)], route)
				}
			}
		}
	}
	for _, rule := range routeAccess.UseCaseRules {
		if _, ok := want[rule]; !ok {
			want[rule] = []string{}
		}
	}
	got := map[iamDomain.Rule][]string{}
	offered, ownerOnly := permissionRules(t, r)
	for _, info := range offered {
		got[info.Rule] = info.Routes
	}
	hidden := []iamDomain.Rule{}
	for rule := range all {
		if _, ok := want[rule]; !ok {
			hidden = append(hidden, rule)
		}
	}
	slices.Sort(hidden)
	assert.Contains(t, hidden, iamDomain.Rule("deliveries.couriers.create"), "a rule checked in its use case only")
	assert.Equal(t, hidden, ownerOnly, "the rules left out are listed as owner-only")
	for rule := range want {
		slices.Sort(want[rule])
	}
	for rule := range got {
		slices.Sort(got[rule])
	}
	for rule, routes := range want {
		assert.Equal(t, routes, got[rule], "%s: offered for exactly its routes that aren't owner-only", rule)
	}
	for rule := range got {
		_, ok := want[rule]
		assert.True(t, ok, "%s is offered, but every route it allows is owner-only (or it is no route's rule)", rule)
	}
	for rule, routes := range got {
		for _, route := range routes {
			key, _, _ := strings.Cut(route, " (")
			assert.False(t, gated[key], "%s is offered for %s, which only owners and admins may call", rule, route)
		}
	}
}

// The call-graph check sees an admin check behind a handler's use-case
// interface, a helper on the way (application/banking admin), and a fixed
// role gate run inside the handler (iam, the order-total repair); a write
// open to rules reaches none.
func TestAdminCheckedWrites_findsChecksInUseCases(t *testing.T) {
	checked := adminCheckedWrites(t, testRouter(t))
	for key, check := range map[string]string{
		"POST /api/v1/deliveries/couriers":         "internal/tenant.IsTenantAdmin",
		"POST /api/v1/bank-connections/:id/sync":   "internal/tenant.IsTenantAdmin",
		"POST /api/v1/vat-returns/filed-elsewhere": "internal/tenant.IsTenantOwner",
		"POST /api/v1/iam/groups":                  "infrastructure/middleware.RequireRole$1",
		"POST /api/v1/invoices/order-total-repair": "infrastructure/middleware.RequireRole$1",
		// #244: dead letters check for a super admin in their use case.
		"POST /api/v1/admin/dead-letters/:stream/:seq/retry": "internal/tenant.IsSuperAdmin",
		"DELETE /api/v1/admin/dead-letters/:stream/:seq":     "internal/tenant.IsSuperAdmin",
	} {
		if assert.Contains(t, checked, key) {
			assert.Equal(t, check, checked[key][len(checked[key])-1], key)
		}
	}
	// Every use case reaches tenant.IsSuperAdmin through tenant.WithTenant
	// (the RLS bypass): that is no check on the caller.
	for _, key := range []string{"POST /api/v1/pms/products", "POST /api/v1/collections", "POST /api/v1/invoices"} {
		assert.NotContains(t, checked, key, "open to rules")
	}
}
