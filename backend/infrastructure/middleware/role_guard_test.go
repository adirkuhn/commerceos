package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakePermissions struct {
	granted map[iamDomain.Rule]bool
	err     error
	asked   []iamDomain.Rule
}

func (f *fakePermissions) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	f.asked = append(f.asked, rule)
	return f.granted[rule], f.err
}

var testAccess = middleware.RouteAccess{
	Systems: map[string]middleware.System{
		"invoices":         {Name: "oms"},
		"pms":              {Name: "pms", Namespace: true},
		"picking-sessions": {Name: "wms"},
	},
	Staff: []string{"POST /api/v1/picking-sessions/:id/scan"},
	Read:  []string{"POST /api/v1/invoices/bulk/pdf"},
}

func guardedRouter(t *testing.T, role middleware.Role, perms middleware.PermissionChecker) *gin.Engine {
	t.Helper()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		claims := validClaims()
		claims.Role = role
		token := makeToken(t, claims)
		c.Request.Header.Set("Authorization", "Bearer "+token)
	})
	r.Use(middleware.JWT([]byte(testSecret)))
	guard := middleware.NewRoleGuard(testAccess, perms)
	r.Use(guard.Handler())
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	r.GET("/api/v1/invoices", ok)
	r.POST("/api/v1/invoices", ok)
	r.POST("/api/v1/invoices/:id/send", ok)
	r.DELETE("/api/v1/invoices/:id", ok)
	r.POST("/api/v1/invoices/:id/payments", ok)
	r.DELETE("/api/v1/invoices/:id/payments/:paymentId", ok)
	r.PATCH("/api/v1/pms/products/:id", ok)
	r.POST("/api/v1/invoices/bulk/pdf", ok)
	r.POST("/api/v1/picking-sessions/:id/scan", ok)
	guard.Load(r.Routes())
	return r
}

func call(r *gin.Engine, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func errorOf(t *testing.T, w *httptest.ResponseRecorder) middleware.APIError {
	t.Helper()
	var body middleware.APIResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotNil(t, body.Error)
	return *body.Error
}

func TestRoleGuard_customerUserWithoutRuleIsRefusedWrites(t *testing.T) {
	r := guardedRouter(t, middleware.RoleCustomerUser, &fakePermissions{})
	for _, tc := range []struct{ method, path, rule string }{
		{http.MethodPost, "/api/v1/invoices", "oms.invoices.create"},
		{http.MethodPost, "/api/v1/invoices/11111111-1111-1111-1111-111111111111/send", "oms.invoices.send"},
		{http.MethodDelete, "/api/v1/invoices/11111111-1111-1111-1111-111111111111", "oms.invoices.delete"},
		{http.MethodPatch, "/api/v1/pms/products/11111111-1111-1111-1111-111111111111", "pms.products.update"},
	} {
		w := call(r, tc.method, tc.path)
		require.Equal(t, http.StatusForbidden, w.Code, "%s %s", tc.method, tc.path)
		e := errorOf(t, w)
		assert.Equal(t, "READ_ONLY_ROLE", e.Code)
		assert.Equal(t, tc.rule, e.Detail, "the refusal names the rule that would grant it")
	}
}

func TestRoleGuard_customerUserReadsStaffAndReadPosts(t *testing.T) {
	perms := &fakePermissions{}
	r := guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodGet, "/api/v1/invoices").Code)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices/bulk/pdf").Code)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/picking-sessions/x/scan").Code)
	assert.Empty(t, perms.asked, "reads and staff work need no rule lookup")
}

func TestRoleGuard_customerUserWithTheRuleMayWrite(t *testing.T) {
	perms := &fakePermissions{granted: map[iamDomain.Rule]bool{"oms.invoices.create": true}}
	r := guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices").Code)
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodDelete, "/api/v1/invoices/x").Code,
		"one rule grants only its own write")
}

// #208: a rule grants one kind of change on one kind of record. Deleting
// an invoice's payment is not deleting the invoice, and the other way
// round.
func TestRoleGuard_subRecordRuleIsNotTheRecordRule(t *testing.T) {
	const inv = "/api/v1/invoices/11111111-1111-1111-1111-111111111111"
	perms := &fakePermissions{granted: map[iamDomain.Rule]bool{"oms.invoice_payments.delete": true}}
	r := guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodDelete, inv+"/payments/22222222-2222-2222-2222-222222222222").Code)
	w := call(r, http.MethodDelete, inv)
	require.Equal(t, http.StatusForbidden, w.Code, "deleting a payment does not allow deleting the invoice")
	assert.Equal(t, "oms.invoices.delete", errorOf(t, w).Detail)

	perms = &fakePermissions{granted: map[iamDomain.Rule]bool{"oms.invoices.delete": true}}
	r = guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodDelete, inv).Code)
	w = call(r, http.MethodDelete, inv+"/payments/22222222-2222-2222-2222-222222222222")
	require.Equal(t, http.StatusForbidden, w.Code, "deleting the invoice does not allow deleting its payments")
	assert.Equal(t, "oms.invoice_payments.delete", errorOf(t, w).Detail)
}

// A route Load has not classified (no system for it) is refused, not
// guessed.
func TestRoleGuard_unclassifiedWriteIsRefused(t *testing.T) {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		claims := validClaims()
		claims.Role = middleware.RoleCustomerUser
		c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
	})
	r.Use(middleware.JWT([]byte(testSecret)))
	guard := middleware.NewRoleGuard(testAccess, &fakePermissions{granted: map[iamDomain.Rule]bool{"x.unknown.create": true}})
	r.Use(guard.Handler())
	r.POST("/api/v1/unknown", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	guard.Load(r.Routes())
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodPost, "/api/v1/unknown").Code)
}

func TestRoleGuard_ownerAdminAndSuperAdminWrite(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin} {
		perms := &fakePermissions{}
		r := guardedRouter(t, role, perms)
		assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices").Code, role)
		assert.Empty(t, perms.asked, role)
	}
}

func TestRoleGuard_unknownRoleIsRefused(t *testing.T) {
	r := guardedRouter(t, middleware.Role("guest"), &fakePermissions{})
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodPost, "/api/v1/invoices").Code)
}

func TestRoleGuard_permissionLookupFailureIs500(t *testing.T) {
	r := guardedRouter(t, middleware.RoleCustomerUser, &fakePermissions{err: errors.New("db down")})
	assert.Equal(t, http.StatusInternalServerError, call(r, http.MethodPost, "/api/v1/invoices").Code)
}

func routes(keys ...string) gin.RoutesInfo {
	var out gin.RoutesInfo
	for _, k := range keys {
		method, path, _ := strings.Cut(k, " ")
		out = append(out, gin.RouteInfo{Method: method, Path: path})
	}
	return out
}

func TestRouteAccess_Rules(t *testing.T) {
	access := middleware.RouteAccess{
		Systems: map[string]middleware.System{
			"invoices":  {Name: "oms"},
			"customers": {Name: "contacts"},
			"pms":       {Name: "pms", Namespace: true},
		},
		Named: map[string]iamDomain.Rule{
			"POST /api/v1/invoices/:id/duplicate": "oms.invoices.create",
		},
	}
	table := access.Rules(routes(
		"GET /api/v1/invoices",
		"POST /api/v1/invoices",
		"PUT /api/v1/invoices/:id",
		"DELETE /api/v1/invoices/:id",
		"POST /api/v1/invoices/:id/send",
		"POST /api/v1/invoices/:id/duplicate",
		"PUT /api/v1/invoices/:id/layout",
		"POST /api/v1/invoices/:id/payments",
		"DELETE /api/v1/invoices/:id/payments/:paymentId",
		"POST /api/v1/invoices/bulk/send",
		"POST /api/v1/customers/:id/shipping-addresses",
		"PATCH /api/v1/customers/:id/shipping-addresses/:addressId",
		"DELETE /api/v1/customers/:id/shipping-addresses/:addressId",
		"GET /api/v1/customers/:id/notes",
		"POST /api/v1/customers/:id/notes",
		"POST /api/v1/customers/company-names-from-billing",
		"GET /api/v1/customers/company-names-from-billing",
		"POST /api/v1/customers/:id/line-items",
		"POST /api/v1/customers/:id/line-items/:lineId/link",
		"POST /api/v1/pms/products",
		"POST /api/v1/pms/products/:id/merge-preview",
		"POST /api/v1/pms/categories/:id/children",
		"DELETE /api/v1/pms",
		"POST /api/v1/unknown",
		"POST /elsewhere",
	))
	assert.Equal(t, map[string]iamDomain.Rule{
		"POST /api/v1/invoices":                                      "oms.invoices.create",
		"PUT /api/v1/invoices/:id":                                   "oms.invoices.update",
		"DELETE /api/v1/invoices/:id":                                "oms.invoices.delete",
		"POST /api/v1/invoices/:id/send":                             "oms.invoices.send",
		"POST /api/v1/invoices/:id/duplicate":                        "oms.invoices.create",
		"PUT /api/v1/invoices/:id/layout":                            "oms.invoice_layout.update",
		"POST /api/v1/invoices/:id/payments":                         "oms.invoice_payments.create",
		"DELETE /api/v1/invoices/:id/payments/:paymentId":            "oms.invoice_payments.delete",
		"POST /api/v1/invoices/bulk/send":                            "oms.invoices.send",
		"POST /api/v1/customers/:id/shipping-addresses":              "contacts.customer_shipping_addresses.create",
		"PATCH /api/v1/customers/:id/shipping-addresses/:addressId":  "contacts.customer_shipping_addresses.update",
		"DELETE /api/v1/customers/:id/shipping-addresses/:addressId": "contacts.customer_shipping_addresses.delete",
		"POST /api/v1/customers/:id/line-items":                      "contacts.customer_line_items.create",
		"POST /api/v1/customers/:id/line-items/:lineId/link":         "contacts.customer_line_items.link",
		"POST /api/v1/customers/:id/notes":                           "contacts.customer_notes.create",
		"POST /api/v1/customers/company-names-from-billing":          "contacts.customers.company_names_from_billing",
		"POST /api/v1/pms/products":                                  "pms.products.create",
		"POST /api/v1/pms/products/:id/merge-preview":                "pms.products.merge_preview",
		"POST /api/v1/pms/categories/:id/children":                   "pms.categories.children",
		"DELETE /api/v1/pms":                                         "pms.pms.delete",
	}, table, "unclassified and non-API routes get no rule")
}

func TestSingular(t *testing.T) {
	for plural, one := range map[string]string{
		"customers": "customer", "invoices": "invoice", "addresses": "address",
		"categories": "category", "batches": "batch", "boxes": "box",
		"sales-orders": "sales-order", "statuses": "status", "series": "series",
	} {
		assert.Equal(t, one, middleware.Singular(plural), plural)
	}
}

// A route whose path parameter picks the change (/bulk/:action) takes its
// rule from that parameter; a value without a rule is refused.
func TestRoleGuard_ruleByPathParameter(t *testing.T) {
	access := middleware.RouteAccess{
		Systems: map[string]middleware.System{"incoming-documents": {Name: "finance"}},
		ByParam: map[string]middleware.ParamRules{
			"POST /api/v1/incoming-documents/bulk/:action": {Param: "action", Rules: map[string]iamDomain.Rule{
				"delete": "finance.incoming_documents.delete",
				"book":   "finance.incoming_documents.book",
			}},
		},
		UseCaseRules: []iamDomain.Rule{"oms.line_item.refund"},
	}
	perms := &fakePermissions{granted: map[iamDomain.Rule]bool{"finance.incoming_documents.book": true}}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		claims := validClaims()
		claims.Role = middleware.RoleCustomerUser
		c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
	})
	r.Use(middleware.JWT([]byte(testSecret)))
	guard := middleware.NewRoleGuard(access, perms)
	r.Use(guard.Handler())
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	r.POST("/api/v1/incoming-documents", ok)
	r.POST("/api/v1/incoming-documents/bulk/:action", ok)
	guard.Load(r.Routes())

	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/incoming-documents/bulk/book").Code)
	w := call(r, http.MethodPost, "/api/v1/incoming-documents/bulk/delete")
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "finance.incoming_documents.delete", errorOf(t, w).Detail)
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodPost, "/api/v1/incoming-documents/bulk/other").Code)

	assert.Equal(t, []iamDomain.RuleInfo{
		{Rule: "finance.incoming_documents.book", Routes: []string{"POST /api/v1/incoming-documents/bulk/:action (action=book)"}},
		{Rule: "finance.incoming_documents.create", Routes: []string{"POST /api/v1/incoming-documents"}},
		{Rule: "finance.incoming_documents.delete", Routes: []string{"POST /api/v1/incoming-documents/bulk/:action (action=delete)"}},
		{Rule: "oms.line_item.refund", Routes: []string{}},
	}, guard.Catalogue(), "the catalogue is every rule the guard checks, plus the use cases' own")
}

// Staff and read routes need no rule, so the catalogue doesn't offer one
// for them.
func TestRoleGuard_catalogueLeavesOutOpenRoutes(t *testing.T) {
	guard := middleware.NewRoleGuard(testAccess, &fakePermissions{})
	guard.Load(routes("POST /api/v1/picking-sessions/:id/scan", "POST /api/v1/invoices/bulk/pdf", "POST /api/v1/invoices"))
	assert.Equal(t, []iamDomain.RuleInfo{{Rule: "oms.invoices.create", Routes: []string{"POST /api/v1/invoices"}}}, guard.Catalogue())
}

// #222: a rule may include the sub-steps of its action. Such a route
// passes with its own rule or an including one; the refusal still names
// its own rule, the own rule is asked first, and the catalogue lists the
// included route under the including rule too.
func TestRoleGuard_includedRoutes(t *testing.T) {
	access := middleware.RouteAccess{
		Systems:  map[string]middleware.System{"pms": {Name: "pms", Namespace: true}},
		Includes: map[iamDomain.Rule][]string{"pms.products.create": {"POST /api/v1/pms/products/:id/variants"}},
	}
	build := func(perms *fakePermissions) (*gin.Engine, *middleware.RoleGuard) {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			claims := validClaims()
			claims.Role = middleware.RoleCustomerUser
			c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
		})
		r.Use(middleware.JWT([]byte(testSecret)))
		guard := middleware.NewRoleGuard(access, perms)
		r.Use(guard.Handler())
		ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
		r.POST("/api/v1/pms/products", ok)
		r.POST("/api/v1/pms/products/:id/variants", ok)
		r.PATCH("/api/v1/pms/variants/:id", ok)
		guard.Load(r.Routes())
		return r, guard
	}
	const variants = "/api/v1/pms/products/11111111-1111-1111-1111-111111111111/variants"

	perms := &fakePermissions{granted: map[iamDomain.Rule]bool{"pms.products.create": true}}
	r, guard := build(perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, variants).Code)
	assert.Equal(t, []iamDomain.Rule{"pms.products.variants", "pms.products.create"}, perms.asked, "own rule first")
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodPatch, "/api/v1/pms/variants/x").Code, "only the declared routes")
	assert.Equal(t, []iamDomain.RuleInfo{
		{Rule: "pms.products.create", Routes: []string{"POST /api/v1/pms/products", "POST /api/v1/pms/products/:id/variants"}},
		{Rule: "pms.products.variants", Routes: []string{"POST /api/v1/pms/products/:id/variants"}},
		{Rule: "pms.variants.update", Routes: []string{"PATCH /api/v1/pms/variants/:id"}},
	}, guard.Catalogue())

	perms = &fakePermissions{granted: map[iamDomain.Rule]bool{"pms.products.variants": true}}
	r, _ = build(perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, variants).Code)
	assert.Equal(t, []iamDomain.Rule{"pms.products.variants"}, perms.asked, "the own rule suffices: one lookup")

	r, _ = build(&fakePermissions{})
	w := call(r, http.MethodPost, variants)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "pms.products.variants", errorOf(t, w).Detail)
}

// #231: a write let through only by an including rule reaches only the
// caller's own records -- the guard says so in the request's context, for
// the use case to check. Through the route's own rule, or as owner or
// admin, it is not marked.
func TestRoleGuard_includedGrantMarksOwnRecordsOnly(t *testing.T) {
	access := middleware.RouteAccess{
		Systems:       map[string]middleware.System{"sales-orders": {Name: "oms"}, "sales-order-drafts": {Name: "oms"}},
		Includes:      map[iamDomain.Rule][]string{"oms.sales_orders.create": {"PUT /api/v1/sales-order-drafts/:id"}},
		OwnRecordOnly: []string{"PUT /api/v1/sales-order-drafts/:id"},
	}
	send := func(role middleware.Role, granted ...iamDomain.Rule) (int, bool) {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			claims := validClaims()
			claims.Role = role
			c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
		})
		r.Use(middleware.JWT([]byte(testSecret)))
		perms := &fakePermissions{granted: map[iamDomain.Rule]bool{}}
		for _, g := range granted {
			perms.granted[g] = true
		}
		guard := middleware.NewRoleGuard(access, perms)
		r.Use(guard.Handler())
		var marked bool
		r.POST("/api/v1/sales-orders", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		r.PUT("/api/v1/sales-order-drafts/:id", func(c *gin.Context) {
			marked = tenant.OwnRecordsOnly(c.Request.Context())
			c.Status(http.StatusNoContent)
		})
		guard.Load(r.Routes())
		w := call(r, http.MethodPut, "/api/v1/sales-order-drafts/x")
		return w.Code, marked
	}

	code, marked := send(middleware.RoleCustomerUser, "oms.sales_orders.create")
	assert.Equal(t, http.StatusNoContent, code)
	assert.True(t, marked, "through the including rule: own records only")

	code, marked = send(middleware.RoleCustomerUser, "oms.sales_orders.create", "oms.sales_order_drafts.update")
	assert.Equal(t, http.StatusNoContent, code)
	assert.False(t, marked, "the route's own rule: any record")

	code, marked = send(middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusNoContent, code)
	assert.False(t, marked, "owner and admin: any record")
}

// #231 follow-up: an owner-only route (behind a fixed owner/admin role
// gate) takes no rule. The catalogue doesn't offer one for it -- a rule
// that only reaches owner-only routes is left out -- and the guard turns a
// customer_user away whatever they were granted, as the gate would.
func TestRoleGuard_ownerOnlyRoutesTakeNoRule(t *testing.T) {
	access := middleware.RouteAccess{
		Systems: map[string]middleware.System{"settings": {Name: "settings"}, "invoices": {Name: "oms"}},
		OwnerOnly: []string{
			"/api/v1/settings",                   // every write under it
			"POST /api/v1/invoices/order-repair", // one route
		},
	}
	build := func(role middleware.Role, granted ...iamDomain.Rule) (*gin.Engine, *middleware.RoleGuard) {
		perms := &fakePermissions{granted: map[iamDomain.Rule]bool{}}
		for _, g := range granted {
			perms.granted[g] = true
		}
		r := gin.New()
		r.Use(func(c *gin.Context) {
			claims := validClaims()
			claims.Role = role
			c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
		})
		r.Use(middleware.JWT([]byte(testSecret)))
		guard := middleware.NewRoleGuard(access, perms)
		r.Use(guard.Handler())
		ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
		r.PATCH("/api/v1/settings/tenant", ok)
		r.DELETE("/api/v1/settings/api-keys/:id", ok)
		r.POST("/api/v1/invoices", ok)
		r.POST("/api/v1/invoices/order-repair", ok)
		guard.Load(r.Routes())
		return r, guard
	}

	_, guard := build(middleware.RoleCustomerOwner)
	assert.Equal(t, []iamDomain.RuleInfo{{Rule: "oms.invoices.create", Routes: []string{"POST /api/v1/invoices"}}}, guard.Catalogue())
	assert.Equal(t, []iamDomain.Rule{"oms.invoices.order_repair", "settings.settings_api_keys.delete", "settings.settings_tenant.update"}, guard.OwnerOnlyRules(),
		"the rules left out because only owners and admins make their writes, so an old grant of one can say so")

	r, _ := build(middleware.RoleCustomerUser, "settings.tenant.update", "oms.invoices.order_repair", "oms.invoices.create")
	for _, c := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/settings/tenant"},
		{http.MethodDelete, "/api/v1/settings/api-keys/x"},
		{http.MethodPost, "/api/v1/invoices/order-repair"},
	} {
		w := call(r, c.method, c.path)
		require.Equal(t, http.StatusForbidden, w.Code, c.path)
		assert.Equal(t, "FORBIDDEN", errorOf(t, w).Code, "an owner-only route names no rule to ask for")
	}
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices").Code)

	for _, role := range []middleware.Role{middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin} {
		r, _ := build(role)
		assert.Equal(t, http.StatusNoContent, call(r, http.MethodPatch, "/api/v1/settings/tenant").Code, role)
	}

	assert.True(t, access.IsOwnerOnly(http.MethodPatch, "/api/v1/settings/tenant"))
	assert.False(t, access.IsOwnerOnly(http.MethodPost, "/api/v1/settings-other"), "a path prefix ends at a segment")
	assert.False(t, access.IsOwnerOnly(http.MethodGet, "/api/v1/settings/tenant"), "reads are open")
}

// #244: super-admin-only writes (the scheduler, dead letters) are listed
// on their own, and are owner-only to the guard as well: no rule for
// them, and a customer_user is turned away.
func TestRouteAccess_superAdminOnly(t *testing.T) {
	access := middleware.RouteAccess{
		OwnerOnly:      []string{"/api/v1/settings"},
		SuperAdminOnly: []string{"/api/v1/admin", "POST /api/v1/scheduler/jobs/:jobKey/run-now"},
	}
	for _, c := range []struct {
		method, path     string
		ownerOnly, super bool
	}{
		{http.MethodDelete, "/api/v1/admin/dead-letters/:stream/:seq", true, true},
		{http.MethodPost, "/api/v1/scheduler/jobs/:jobKey/run-now", true, true},
		{http.MethodPatch, "/api/v1/settings/tenant", true, false},
		{http.MethodGet, "/api/v1/admin/dead-letters", false, false},
		{http.MethodPost, "/api/v1/administration", false, false},
	} {
		assert.Equal(t, c.ownerOnly, access.IsOwnerOnly(c.method, c.path), "%s %s owner-only", c.method, c.path)
		assert.Equal(t, c.super, access.IsSuperAdminOnly(c.method, c.path), "%s %s super-admin only", c.method, c.path)
	}
}

// #231 follow-up: a route that also removes a record the request names in
// its body (POST /sales-orders with a draft_id) marks a customer_user who
// passes by the route's rule but holds none of OwnRecordUnless's rules:
// only their own record.
func TestRoleGuard_ownRecordUnlessMarksOwnRecordsOnly(t *testing.T) {
	access := middleware.RouteAccess{
		Systems:         map[string]middleware.System{"sales-orders": {Name: "oms"}},
		OwnRecordUnless: map[string][]iamDomain.Rule{"POST /api/v1/sales-orders": {"oms.sales_order_drafts.delete"}},
	}
	send := func(role middleware.Role, granted ...iamDomain.Rule) (int, bool) {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			claims := validClaims()
			claims.Role = role
			c.Request.Header.Set("Authorization", "Bearer "+makeToken(t, claims))
		})
		r.Use(middleware.JWT([]byte(testSecret)))
		perms := &fakePermissions{granted: map[iamDomain.Rule]bool{}}
		for _, g := range granted {
			perms.granted[g] = true
		}
		guard := middleware.NewRoleGuard(access, perms)
		r.Use(guard.Handler())
		var marked bool
		r.POST("/api/v1/sales-orders", func(c *gin.Context) {
			marked = tenant.OwnRecordsOnly(c.Request.Context())
			c.Status(http.StatusNoContent)
		})
		guard.Load(r.Routes())
		w := call(r, http.MethodPost, "/api/v1/sales-orders")
		return w.Code, marked
	}

	code, marked := send(middleware.RoleCustomerUser, "oms.sales_orders.create")
	assert.Equal(t, http.StatusNoContent, code)
	assert.True(t, marked, "the route's rule alone: own records only")

	code, marked = send(middleware.RoleCustomerUser, "oms.sales_orders.create", "oms.sales_order_drafts.delete")
	assert.Equal(t, http.StatusNoContent, code)
	assert.False(t, marked, "with the record's own rule: any record")

	code, _ = send(middleware.RoleCustomerUser, "oms.sales_order_drafts.delete")
	assert.Equal(t, http.StatusForbidden, code, "the record's rule does not stand in for the route's")

	for _, role := range []middleware.Role{middleware.RoleCustomerAdmin, middleware.RoleCustomerOwner} {
		code, marked = send(role)
		assert.Equal(t, http.StatusNoContent, code)
		assert.False(t, marked, "%s: any record", role)
	}
}
