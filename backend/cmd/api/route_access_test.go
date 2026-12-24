package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/config"
)

const routeTestSecret = "route-access-test-secret"

// grants is a PermissionChecker holding exactly the rules given.
type grants map[iamDomain.Rule]bool

func (g grants) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	return g[rule], nil
}

// granted is what the shared router's PermissionChecker answers; a test
// sets it with grant.
var granted = grants{}

type currentGrants struct{}

func (currentGrants) HasPermission(ctx context.Context, userID string, rule iamDomain.Rule) (bool, error) {
	return granted.HasPermission(ctx, userID, rule)
}

// grant makes the shared router's customer_user hold exactly these rules
// for the rest of the test.
func grant(t *testing.T, g grants) {
	t.Helper()
	granted = g
	t.Cleanup(func() { granted = grants{} })
}

var (
	routerOnce   sync.Once
	sharedRouter *gin.Engine
)

// testRouter is the real router of the API, built once (loading every
// OpenAPI spec takes a while). No database or NATS behind it: the role
// guard answers before any handler runs.
func testRouter(t *testing.T) *gin.Engine {
	t.Helper()
	routerOnce.Do(func() {
		gin.SetMode(gin.TestMode)
		db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=none dbname=none sslmode=disable connect_timeout=1"),
			&gorm.Config{DisableAutomaticPing: true})
		require.NoError(t, err)
		files, err := os.MkdirTemp("", "route-access-")
		require.NoError(t, err)
		cfg := config.Config{
			JWTSecret: routeTestSecret,
			// Mount the POS routes too, so they are classified like the rest.
			LM2LicensePublicKeyURL: "http://127.0.0.1:1/public-key",
			StorageDriver:          "local",
			MediaUploadDir:         filepath.Join(files, "uploads"),
			MediaPrivateDir:        filepath.Join(files, "uploads-private"),
		}
		sharedRouter = newRouter(cfg, db, nil, nil, nil, currentGrants{})
	})
	return sharedRouter
}

func roleToken(t *testing.T, role middleware.Role) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID:   "00000000-0000-0000-0000-000000000001",
		TenantID: "00000000-0000-0000-0000-000000000002",
		Role:     role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString([]byte(routeTestSecret))
	require.NoError(t, err)
	return tok
}

// concretePath fills a gin path's parameters with a uuid, which every
// parameter accepts (RejectMalformedIDs wants one for ids).
func concretePath(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") || strings.HasPrefix(s, "*") {
			segs[i] = "3f1c2a7e-8b4d-4c1e-9a0b-5d6e7f8a9b0c"
		}
	}
	return strings.Join(segs, "/")
}

func send(r *gin.Engine, method, path, token string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, concretePath(path), strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.ServeHTTP(w, req)
	return w
}

func apiError(w *httptest.ResponseRecorder) middleware.APIError {
	var body middleware.APIResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error == nil {
		return middleware.APIError{}
	}
	return *body.Error
}

func isWrite(method string) bool { return method != http.MethodGet && method != http.MethodHead }

func asSet(keys []string) map[string]bool {
	s := map[string]bool{}
	for _, k := range keys {
		s[k] = true
	}
	return s
}

// The rule format the Users page accepts (iam PermissionList).
var ruleFormat = regexp.MustCompile(`^[a-z]+\.[a-z_]+\.[a-z_]+$`)

// TestEveryWriteRouteIsGuarded walks every route the API registers: each
// write must refuse a customer_user without rules with READ_ONLY_ROLE and
// name a valid rule, unless the route access table lists it as staff work
// or a read, or it is a public route (publicWrites). An owner-only route
// (routeAccess.OwnerOnly) is refused for the role. A new route fails
// here until it is classified.
func TestEveryWriteRouteIsGuarded(t *testing.T) {
	r := testRouter(t)
	user := roleToken(t, middleware.RoleCustomerUser)
	open := asSet(append(append([]string{}, routeAccess.Staff...), routeAccess.Read...))
	public := asSet(publicWrites)

	seen := map[string]bool{}
	checked := 0
	for _, rt := range r.Routes() {
		key := middleware.RouteKey(rt.Method, rt.Path)
		seen[key] = true
		if !isWrite(rt.Method) || open[key] || public[key] {
			continue
		}
		checked++
		path := rt.Path
		if pr, ok := routeAccess.ByParam[key]; ok {
			// The parameter picks the rule: try one value that has one.
			for value := range pr.Rules {
				path = strings.Replace(path, ":"+pr.Param, value, 1)
				break
			}
		}
		w := send(r, rt.Method, path, user)
		e := apiError(w)
		if !assert.Equal(t, http.StatusForbidden, w.Code, "%s: a customer_user without rules must get 403 (classify it in route_access.go)", key) {
			continue
		}
		if routeAccess.IsOwnerOnly(rt.Method, rt.Path) {
			// No rule to name: only owners and admins.
			assert.True(t, refusedForRole(w), "%s is owner-only: refused for the role", key)
			continue
		}
		assert.Equal(t, "READ_ONLY_ROLE", e.Code, key)
		assert.Regexp(t, ruleFormat, e.Detail, "%s: the refusal names the rule that grants it", key)
	}
	assert.Greater(t, checked, 300, "the walk must reach the guarded routes")

	for _, key := range append(append(append([]string{}, routeAccess.Staff...), routeAccess.Read...), publicWrites...) {
		assert.True(t, seen[key], "%s is listed in route_access.go but no such route is registered", key)
	}
}

// TestPublicWritesAreOutsideTheJWT: a route may sit in publicWrites only
// while it really is public -- behind the JWT it would belong in the
// role table instead.
func TestPublicWritesAreOutsideTheJWT(t *testing.T) {
	r := testRouter(t)
	user := roleToken(t, middleware.RoleCustomerUser)
	for _, key := range publicWrites {
		method, path, _ := strings.Cut(key, " ")
		w := send(r, method, path, user)
		assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, "%s is behind the role guard, not public", key)
	}
}

// TestCustomerUserMayDoStaffWork: the staff routes pass the guard for a
// customer_user without any rule.
func TestCustomerUserMayDoStaffWork(t *testing.T) {
	r := testRouter(t)
	user := roleToken(t, middleware.RoleCustomerUser)
	staff := asSet(routeAccess.Staff)
	// The owner's calls on #170: warehouse work, handover, notifications
	// and quotes are every role's.
	for _, key := range []string{
		"POST /api/v1/picking-sessions/:id/scan",
		"POST /api/v1/packing-sessions/:id/complete",
		"POST /api/v1/procurement/bookings/:id/scan",
		"POST /api/v1/handovers",
		"POST /api/v1/handovers/scan",
		"POST /api/v1/notifications/:id/read",
		"POST /api/v1/notifications/read-all",
		"POST /api/v1/quotes",
		"PUT /api/v1/quotes/:id",
		"POST /api/v1/quotes/:id/send",
	} {
		assert.True(t, staff[key], "%s should be staff work", key)
	}
	for _, key := range append(append([]string{}, routeAccess.Staff...), routeAccess.Read...) {
		method, path, _ := strings.Cut(key, " ")
		w := send(r, method, path, user)
		assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, key)
	}
}

// Representative writes per area, as the issue reproduced them: a
// customer_user gets 403, an owner gets past the guard, and a
// customer_user holding the rule gets past it too.
func TestRoleGuard_representativeWrites(t *testing.T) {
	cases := []struct {
		method, path string
		rule         iamDomain.Rule
	}{
		{http.MethodPost, "/api/v1/invoices", "oms.invoices.create"},
		{http.MethodPost, "/api/v1/invoices/:id/send", "oms.invoices.send"},
		{http.MethodPost, "/api/v1/customers", "contacts.customers.create"},
		// The rules the admin UI checks before offering an action (useCanWrite).
		{http.MethodPost, "/api/v1/customers/:id/merge", "contacts.customers.merge"},
		{http.MethodPost, "/api/v1/sales-orders", "oms.sales_orders.create"},
		{http.MethodDelete, "/api/v1/customers/:id", "contacts.customers.delete"},
		{http.MethodPost, "/api/v1/customers/company-names-from-billing", "contacts.customers.company_names_from_billing"},
		{http.MethodDelete, "/api/v1/integrations/connections/:id", "integrations.connections.delete"},
		{http.MethodPost, "/api/v1/bank-transactions/:id/matches", "finance.bank_transaction_matches.create"},
		// #208: a sub-record's change has its own rule.
		{http.MethodDelete, "/api/v1/customers/:id/shipping-addresses/:addressId", "contacts.customer_shipping_addresses.delete"},
		{http.MethodDelete, "/api/v1/customers/:id/contact-persons/:personId", "contacts.customer_contact_persons.delete"},
		{http.MethodDelete, "/api/v1/invoices/:id/payments/:payment_id", "oms.invoice_payments.delete"},
		{http.MethodPut, "/api/v1/invoices/:id/layout", "oms.invoice_layout.update"},
		{http.MethodPut, "/api/v1/invoices/:id/exchange-rate", "oms.invoice_exchange_rate.update"},
		{http.MethodPut, "/api/v1/invoices/:id/sender-identity", "oms.invoice_sender_identity.update"},
		{http.MethodPost, "/api/v1/incoming-documents/bulk/delete", "finance.incoming_documents.delete"},
		{http.MethodPost, "/api/v1/incoming-documents/bulk/book", "finance.incoming_documents.book"},
		{http.MethodPost, "/api/v1/pms/products", "pms.products.create"},
		{http.MethodPost, "/api/v1/procurement/purchase-orders", "buying.purchase_orders.create"},
		{http.MethodPost, "/api/v1/inventory/batches/:id/write-off", "wms.batches.write_off"},
		// #295: marking a refund paid back is refunding's own rule.
		{http.MethodPost, "/api/v1/sales-orders/:id/refunds/:refundId/mark-paid", "oms.line_item.refund"},
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	owner := roleToken(t, middleware.RoleCustomerOwner)
	r := testRouter(t)
	for _, tc := range cases {
		key := tc.method + " " + tc.path

		grant(t, grants{})
		w := send(r, tc.method, tc.path, user)
		require.Equal(t, http.StatusForbidden, w.Code, key)
		assert.Equal(t, "READ_ONLY_ROLE", apiError(w).Code, key)
		assert.Equal(t, string(tc.rule), apiError(w).Detail, key)

		w = send(r, tc.method, tc.path, owner)
		assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, "owner: %s", key)

		grant(t, grants{tc.rule: true})
		w = send(r, tc.method, tc.path, user)
		assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, "customer_user with %s: %s", tc.rule, key)
	}
}

// The rules the admin UI checks (useCanWrite) before offering the list
// actions of #210: each must be the rule the guard names for its route, or
// the action stays hidden for good.
func TestRoleGuard_rulesTheAdminChecks(t *testing.T) {
	cases := []struct {
		method, path string
		rule         iamDomain.Rule
	}{
		{http.MethodPost, "/api/v1/pms/products/:id/duplicate", "pms.products.duplicate"},
		{http.MethodDelete, "/api/v1/pms/products/:id", "pms.products.delete"},
		{http.MethodPost, "/api/v1/suppliers", "contacts.suppliers.create"},
		{http.MethodDelete, "/api/v1/suppliers/:id", "contacts.suppliers.delete"},
		{http.MethodPost, "/api/v1/inventory/warehouses", "wms.warehouses.create"},
		{http.MethodDelete, "/api/v1/inventory/warehouses/:id", "wms.warehouses.delete"},
		{http.MethodDelete, "/api/v1/procurement/purchase-orders/:id", "buying.purchase_orders.delete"},
		{http.MethodPost, "/api/v1/procurement/purchase-orders/documents", "buying.purchase_orders.create_from_document"},
		{http.MethodPost, "/api/v1/coupons", "marketing.coupons.create"},
		{http.MethodDelete, "/api/v1/coupons/:id", "marketing.coupons.delete"},
		{http.MethodPost, "/api/v1/promotions", "marketing.promotions.create"},
		{http.MethodDelete, "/api/v1/promotions/:id", "marketing.promotions.delete"},
		{http.MethodPost, "/api/v1/collections", "pms.collections.create"},
		{http.MethodDelete, "/api/v1/collections/:id", "pms.collections.delete"},
		{http.MethodPost, "/api/v1/invoices/external", "oms.invoices.external"},
		{http.MethodPost, "/api/v1/incoming-documents", "finance.incoming_documents.create"},
		{http.MethodPost, "/api/v1/bank-accounts", "finance.bank_accounts.create"},
		{http.MethodPost, "/api/v1/bank-imports", "finance.bank_imports.create"},
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	r := testRouter(t)
	for _, tc := range cases {
		key := tc.method + " " + tc.path

		grant(t, grants{})
		w := send(r, tc.method, tc.path, user)
		require.Equal(t, http.StatusForbidden, w.Code, key)
		assert.Equal(t, string(tc.rule), apiError(w).Detail, key)

		grant(t, grants{tc.rule: true})
		w = send(r, tc.method, tc.path, user)
		assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, "customer_user with %s: %s", tc.rule, key)
	}
}

// A customer_user reads their own rules (#207): a read, so the role guard
// lets it through, and the iam group's owner/admin check exempts it.
func TestCustomerUserReadsOwnPermissions(t *testing.T) {
	r := testRouter(t)
	w := send(r, http.MethodGet, "/api/v1/iam/me/permissions", roleToken(t, middleware.RoleCustomerUser))
	assert.NotEqual(t, http.StatusForbidden, w.Code, w.Body.String())
	w = send(r, http.MethodGet, "/api/v1/iam/permission-rules", roleToken(t, middleware.RoleCustomerUser))
	assert.Equal(t, http.StatusForbidden, w.Code, "the rule list is for owners and admins")
}

// actionRulesFile is the admin's table of the actions it offers a
// read-only user (#222): for each button, the rules it checks
// (useCanWrite) and every write route its action calls. The pages read
// their rules from it.
const actionRulesFile = "../../../frontend/src/auth/actionRules.json"

type adminAction struct {
	Button string           `json:"button"`
	Rules  []iamDomain.Rule `json:"rules"`
	Routes []string         `json:"routes"`
}

// TestEveryAdminActionIsCoveredByItsRules (#222): a read-only user holding
// exactly the rules a button checks gets past the role guard on every
// route the action behind it calls, so no offered action is refused
// halfway. A route an action starts calling, or a rule a button stops
// checking, fails here until a rule covers it (its own, or an including
// rule declared in route_access.go). An owner/admin-only route (a fixed
// role gate, routeAccess.OwnerOnly) refuses it whatever its rules: an
// action must not call one.
func TestEveryAdminActionIsCoveredByItsRules(t *testing.T) {
	raw, err := os.ReadFile(actionRulesFile)
	require.NoError(t, err)
	var actions map[string]adminAction
	require.NoError(t, json.Unmarshal(raw, &actions))
	require.NotEmpty(t, actions)

	r := testRouter(t)
	registered := map[string]bool{}
	for _, rt := range r.Routes() {
		registered[middleware.RouteKey(rt.Method, rt.Path)] = true
	}
	gated := roleGatedWrites(t, r)
	user := roleToken(t, middleware.RoleCustomerUser)
	for name, action := range actions {
		require.NotEmpty(t, action.Rules, name)
		require.NotEmpty(t, action.Routes, name)
		held := grants{}
		for _, rule := range action.Rules {
			held[rule] = true
		}
		grant(t, held)
		for _, key := range action.Routes {
			if !assert.True(t, registered[key], "%s: %s is not a route of the API", name, key) {
				continue
			}
			method, path, _ := strings.Cut(key, " ")
			w := send(r, method, path, user)
			assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code,
				"%s (%s): a read-only user holding %v is refused %s; the rule it needs: %s",
				name, action.Button, action.Rules, key, apiError(w).Detail)
			// Behind a fixed role gate: refused for the role, whatever
			// the rules -- found by the gate in the route's chain too,
			// since a group's module check or request validation may
			// answer first here.
			assert.False(t, refusedForRole(w) || gated[key] || routeAccess.IsOwnerOnly(method, path),
				"%s (%s): %s is for owners and admins only (a fixed role gate), so no rule lets a read-only user make it", name, action.Button, key)
		}
	}
}

// refusedForRole: the 403 of a fixed owner/admin role gate
// (middleware.RequireRole), which no rule gets past.
func refusedForRole(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusForbidden && apiError(w).Code == "FORBIDDEN" && apiError(w).Message == "insufficient role"
}

// TestRoleGuard_includedRoutes (#222, option A): a rule allows the
// sub-steps of its action declared in routeAccess.Includes, next to the
// sub-step's own rule -- and nothing more.
func TestRoleGuard_includedRoutes(t *testing.T) {
	cases := []struct {
		method, path string
		own, incl    iamDomain.Rule
	}{
		{http.MethodPost, "/api/v1/bank-imports/preview", "finance.bank_imports.preview", "finance.bank_imports.create"},
		{http.MethodPost, "/api/v1/sales-order-drafts", "oms.sales_order_drafts.create", "oms.sales_orders.create"},
		{http.MethodPut, "/api/v1/sales-order-drafts/:id", "oms.sales_order_drafts.update", "oms.sales_orders.create"},
		{http.MethodDelete, "/api/v1/sales-order-drafts/:id", "oms.sales_order_drafts.delete", "oms.sales_orders.create"},
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	r := testRouter(t)
	for _, tc := range cases {
		key := tc.method + " " + tc.path
		for _, held := range []iamDomain.Rule{tc.own, tc.incl} {
			grant(t, grants{held: true})
			w := send(r, tc.method, tc.path, user)
			assert.NotEqual(t, "READ_ONLY_ROLE", apiError(w).Code, "customer_user with %s: %s", held, key)
		}
		// Without either, the refusal names the route's own rule.
		grant(t, grants{"pms.products.update": true})
		w := send(r, tc.method, tc.path, user)
		require.Equal(t, http.StatusForbidden, w.Code, key)
		assert.Equal(t, string(tc.own), apiError(w).Detail, key)
	}
}

// #231: a "create" rule changes no record that existed before the action.
// The sub-steps that address an existing record by its path -- a
// product's variants and SKUs, an account's CSV mapping -- need their own
// rule; the action sends them with its own call instead (a simple product
// with its SKU, an import with its mapping). A collection's products have
// no route of their own any more (#247): its create and update calls send
// them.
func TestRoleGuard_createRulesChangeNoExistingRecord(t *testing.T) {
	cases := []struct {
		held         iamDomain.Rule
		method, path string
		own          iamDomain.Rule
	}{
		{"pms.products.create", http.MethodPost, "/api/v1/pms/products/:id/variants", "pms.product_variants.create"},
		{"pms.products.create", http.MethodPost, "/api/v1/pms/variants/:id/skus", "pms.variant_skus.create"},
		{"finance.bank_imports.create", http.MethodPut, "/api/v1/bank-accounts/:id/csv-mapping", "finance.bank_account_csv_mapping.update"},
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	r := testRouter(t)
	for _, tc := range cases {
		grant(t, grants{tc.held: true})
		w := send(r, tc.method, tc.path, user)
		require.Equal(t, http.StatusForbidden, w.Code, "%s with %s", tc.path, tc.held)
		assert.Equal(t, string(tc.own), apiError(w).Detail, tc.path)
	}
	// An including rule allows only what is declared.
	grant(t, grants{"oms.sales_orders.create": true})
	for _, key := range []string{"PATCH /api/v1/sales-orders/:id", "DELETE /api/v1/sales-orders/:id"} {
		method, path, _ := strings.Cut(key, " ")
		assert.Equal(t, "READ_ONLY_ROLE", apiError(send(r, method, path, user)).Code, key)
	}
}

// TestIncludedRoutesAreGuardedWrites: every route an including rule
// declares is a registered write that has a rule of its own (not staff,
// read or public work), and the including rule is one the guard checks.
func TestIncludedRoutesAreGuardedWrites(t *testing.T) {
	r := testRouter(t)
	rules := routeAccess.Rules(r.Routes())
	checked := map[iamDomain.Rule]bool{}
	for _, rule := range rules {
		checked[rule] = true
	}
	open := asSet(append(append(append([]string{}, routeAccess.Staff...), routeAccess.Read...), publicWrites...))
	require.NotEmpty(t, routeAccess.Includes)
	for incl, keys := range routeAccess.Includes {
		assert.True(t, checked[incl], "%s includes routes but no route checks it", incl)
		for _, key := range keys {
			_, ruled := rules[key]
			assert.True(t, ruled && !open[key], "%s includes %s, which is not a guarded write route", incl, key)
			assert.NotEqual(t, incl, rules[key], "%s already allows %s", incl, key)
		}
	}
}

// #224: a rule reads as a change -- adding to a record's sub-collection is
// <parent>_<child>.create, not <parents>.<child> -- and a bulk delete
// needs the same rule as deleting one.
func TestRoleGuard_ruleNamesEndInAChange(t *testing.T) {
	cases := []struct {
		method, path string
		rule         iamDomain.Rule
	}{
		{http.MethodPost, "/api/v1/pms/products/:id/variants", "pms.product_variants.create"},
		{http.MethodPost, "/api/v1/pms/variants/:id/skus", "pms.variant_skus.create"},
		{http.MethodPost, "/api/v1/pms/skus/:id/weight-packages", "pms.sku_weight_packages.create"},
		{http.MethodPost, "/api/v1/procurement/purchase-orders/:id/line-items", "buying.purchase_order_line_items.create"},
		{http.MethodPost, "/api/v1/procurement/purchase-orders/:id/invoices", "buying.purchase_order_invoices.create"},
		{http.MethodPost, "/api/v1/bank-accounts/:id/transactions", "finance.bank_account_transactions.create"},
		{http.MethodPost, "/api/v1/theme/themes/:themeId/sessions", "storefront.theme_sessions.create"},
		{http.MethodPost, "/api/v1/sent-emails/bulk-delete", "oms.sent_emails.delete"},
		{http.MethodDelete, "/api/v1/sent-emails/:id", "oms.sent_emails.delete"},
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	r := testRouter(t)
	for _, tc := range cases {
		key := tc.method + " " + tc.path
		if routeAccess.IsOwnerOnly(tc.method, tc.path) {
			// Refused for the role, naming no rule: the rule is the one
			// the snapshot shows.
			assert.Equal(t, tc.rule, routeAccess.Rules(r.Routes())[key], key)
			continue
		}
		grant(t, grants{})
		w := send(r, tc.method, tc.path, user)
		require.Equal(t, http.StatusForbidden, w.Code, key)
		assert.Equal(t, string(tc.rule), apiError(w).Detail, key)
	}
}

// Every route routeAccess.Collections names is a registered POST.
func TestCollectionsAreRegisteredPosts(t *testing.T) {
	r := testRouter(t)
	registered := map[string]bool{}
	for _, rt := range r.Routes() {
		registered[middleware.RouteKey(rt.Method, rt.Path)] = true
	}
	for _, key := range routeAccess.Collections {
		assert.True(t, strings.HasPrefix(key, "POST ") && registered[key], "%s is not a registered POST route", key)
	}
}

// #247: PUT /collections/:collectionId/products is gone (the collection's
// own POST and PUT send product_ids since #243). Its rule is no longer
// offered, nor listed as owner-only, so a group's old grant of it shows on
// the Users page as granting nothing (rules.notChecked), as #238 did for
// other retired rules. No data changes.
func TestRetiredCollectionProductsRule(t *testing.T) {
	const retired = iamDomain.Rule("pms.collection_products.update")
	r := testRouter(t)
	for _, rt := range r.Routes() {
		assert.NotEqual(t, "/api/v1/collections/:collectionId/products", rt.Path, "the route is gone")
	}
	offered, ownerOnly := permissionRules(t, r)
	for _, info := range offered {
		assert.NotEqual(t, retired, info.Rule, "the rule is not offered")
	}
	assert.NotContains(t, ownerOnly, retired, "nothing checks it: not owner-only either")
}

// The order refund routes (#295) need a signed-in user.
func TestOrderRefundRoutesNeedASignIn(t *testing.T) {
	r := testRouter(t)
	for _, route := range [][2]string{
		{http.MethodGet, "/api/v1/sales-orders/:id/refunds"},
		{http.MethodPost, "/api/v1/sales-orders/:id/refunds/:refundId/mark-paid"},
	} {
		w := send(r, route[0], route[1], "")
		assert.Equal(t, http.StatusUnauthorized, w.Code, route[1])
	}
}
