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
	out := map[string]bool{}
	signIn := middleware.JWT([]byte(routeTestSecret))
	user := roleToken(t, middleware.RoleCustomerUser)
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
			require.False(t, c.IsAborted(), "the customer_user's token is refused")
			h(c)
			if c.IsAborted() && w.Code == http.StatusForbidden {
				out[key] = true
			}
		}
	}
	return out
}

// gateInHandler are owner/admin-only writes whose role check runs inside
// the handler (after the request is read), so roleGatedWrites can't see
// it; each is in routeAccess.OwnerOnly.
var gateInHandler = []string{
	// iam: the generated wrapper's per-route middleware
	// (handlers/iam RegisterHandler).
	"POST /api/v1/iam/groups",
	"PATCH /api/v1/iam/groups/:id",
	"DELETE /api/v1/iam/groups/:id",
	"POST /api/v1/iam/groups/:id/members",
	"DELETE /api/v1/iam/groups/:id/members/:user_id",
	"POST /api/v1/iam/groups/:id/permissions",
	"DELETE /api/v1/iam/groups/:id/permissions/:rule",
	// handlers/invoices repairRoles.
	"POST /api/v1/invoices/order-total-repair",
}

// ownerOnlyWrites: the registered write routes routeAccess.OwnerOnly names.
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

// TestOwnerOnlyIsEveryFixedRoleGate: routeAccess.OwnerOnly names exactly
// the writes behind a fixed owner/admin role gate. A new owner-only group
// left out would put its rules on the Users page, where they would grant
// nothing; a route listed that no gate guards would hide a rule that works.
func TestOwnerOnlyIsEveryFixedRoleGate(t *testing.T) {
	r := testRouter(t)
	gated := roleGatedWrites(t, r)
	for _, key := range gateInHandler {
		gated[key] = true
	}
	declared := ownerOnlyWrites(t, r)
	for key := range gated {
		assert.True(t, declared[key], "%s is behind a fixed owner/admin role gate: list it in routeAccess.OwnerOnly so its rule is not offered", key)
	}
	for key := range declared {
		assert.True(t, gated[key], "%s is in routeAccess.OwnerOnly but no fixed role gate guards it", key)
	}
	for _, entry := range routeAccess.OwnerOnly {
		matched := false
		for key := range declared {
			method, path, _ := strings.Cut(key, " ")
			if (middleware.RouteAccess{OwnerOnly: []string{entry}}).IsOwnerOnly(method, path) {
				matched = true
				break
			}
		}
		assert.True(t, matched, "routeAccess.OwnerOnly entry %q names no write route", entry)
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

// permissionRules is what GET /iam/permission-rules answers an owner.
func permissionRules(t *testing.T, r *gin.Engine) []iamDomain.RuleInfo {
	t.Helper()
	w := send(r, http.MethodGet, "/api/v1/iam/permission-rules", roleToken(t, middleware.RoleCustomerOwner))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			Rules []struct {
				Rule   iamDomain.Rule `json:"rule"`
				Routes []string       `json:"routes"`
			} `json:"rules"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	out := make([]iamDomain.RuleInfo, len(body.Data.Rules))
	for i, r := range body.Data.Rules {
		out[i] = iamDomain.RuleInfo{Rule: r.Rule, Routes: r.Routes}
	}
	return out
}

// TestPermissionRulesOfferNoOwnerOnlyRoute (#231 follow-up): GET
// /iam/permission-rules offers exactly the rules of the snapshot
// (route_rules.golden) less the routes behind a fixed owner/admin role
// gate -- a rule there would grant nothing -- plus the use cases' own
// rules.
func TestPermissionRulesOfferNoOwnerOnlyRoute(t *testing.T) {
	r := testRouter(t)
	gated := roleGatedWrites(t, r)
	for _, key := range gateInHandler {
		gated[key] = true
	}
	want := map[iamDomain.Rule][]string{}
	for _, line := range strings.Split(strings.TrimSpace(readFile(t, routeRulesGolden)), "\n") {
		route, rule, _ := strings.Cut(line, " -> ")
		if !strings.Contains(rule, ".") {
			continue // staff, read, public
		}
		rule, also, hasAlso := strings.Cut(rule, " (also ")
		key, _, _ := strings.Cut(route, " (")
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
	for _, info := range permissionRules(t, r) {
		got[info.Rule] = info.Routes
	}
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
