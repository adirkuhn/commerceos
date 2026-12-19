package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ownRecordProofs (#231): for each route in routeAccess.OwnRecordOnly, a
// test that sends it through the real role guard, handler and use case as
// a customer_user holding only the including rule, and proves a record
// someone else made is refused while the caller's own is changed.
// TestRouteRulesNeverWiden refuses an inclusion on a route with a path
// parameter that has no proof here.
var ownRecordProofs = map[string]func(t *testing.T){
	"PUT /api/v1/sales-order-drafts/:id":    func(t *testing.T) { proveOwnDraftsOnly(t, http.MethodPut) },
	"DELETE /api/v1/sales-order-drafts/:id": func(t *testing.T) { proveOwnDraftsOnly(t, http.MethodDelete) },
}

func TestOwnRecordOnlyInclusions(t *testing.T) {
	require.NotEmpty(t, routeAccess.OwnRecordOnly)
	for _, key := range routeAccess.OwnRecordOnly {
		proof, ok := ownRecordProofs[key]
		if !assert.True(t, ok, "%s is included for own records only, but no test proves its use case checks it", key) {
			continue
		}
		t.Run(key, proof)
	}
}

// The caller of roleToken, and a colleague.
const (
	callerID    = "00000000-0000-0000-0000-000000000001"
	colleagueID = "00000000-0000-0000-0000-000000000009"
)

type memDrafts struct {
	byID map[string]*omsDomain.OrderDraft
}

func (m *memDrafts) Create(_ context.Context, d *omsDomain.OrderDraft) error {
	m.byID[d.ID] = d
	return nil
}
func (m *memDrafts) FindByID(_ context.Context, id string) (*omsDomain.OrderDraft, error) {
	d, ok := m.byID[id]
	if !ok {
		return nil, omsDomain.ErrDraftNotFound
	}
	cp := *d
	return &cp, nil
}
func (m *memDrafts) List(context.Context, int) ([]omsDomain.OrderDraft, error) { return nil, nil }
func (m *memDrafts) Update(_ context.Context, d *omsDomain.OrderDraft) error {
	m.byID[d.ID] = d
	return nil
}
func (m *memDrafts) Delete(_ context.Context, id string) error {
	if _, ok := m.byID[id]; !ok {
		return omsDomain.ErrDraftNotFound
	}
	delete(m.byID, id)
	return nil
}

// txDB answers every tenant transaction the use case opens.
func txDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 20; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// draftsRouter: the drafts' write routes behind the JWT and the real role
// guard with routeAccess, on the real handler and use case.
func draftsRouter(t *testing.T, repo *memDrafts, perms middleware.PermissionChecker) *gin.Engine {
	t.Helper()
	h := (&omshandler.Handler{}).WithDrafts(appoms.NewOrderDraftsUseCase(txDB(t), repo))
	r := gin.New()
	r.Use(middleware.JWT([]byte(routeTestSecret)))
	guard := middleware.NewRoleGuard(routeAccess, perms)
	r.Use(guard.Handler())
	r.PUT("/api/v1/sales-order-drafts/:id", func(c *gin.Context) { h.UpdateSalesOrderDraft(c, c.Param("id")) })
	r.DELETE("/api/v1/sales-order-drafts/:id", func(c *gin.Context) { h.DeleteSalesOrderDraft(c, c.Param("id")) })
	guard.Load(r.Routes())
	return r
}

func proveOwnDraftsOnly(t *testing.T, method string) {
	fresh := func() *memDrafts {
		return &memDrafts{byID: map[string]*omsDomain.OrderDraft{
			"mine":   {ID: "mine", CreatedBy: callerID, Content: json.RawMessage(`{}`)},
			"theirs": {ID: "theirs", CreatedBy: colleagueID, Content: json.RawMessage(`{"customer_note":"keep"}`)},
		}}
	}
	do := func(r *gin.Engine, token, id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/sales-order-drafts/"+id, strings.NewReader(`{"content":{"customer_note":"changed"}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		r.ServeHTTP(w, req)
		return w
	}
	user := roleToken(t, middleware.RoleCustomerUser)
	ok := http.StatusOK
	if method == http.MethodDelete {
		ok = http.StatusNoContent
	}

	// Only "create orders": a colleague's draft is refused and untouched,
	// one's own is changed.
	repo := fresh()
	r := draftsRouter(t, repo, grants{"oms.sales_orders.create": true})
	w := do(r, user, "theirs")
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Equal(t, "SALES_ORDER_DRAFT_NOT_YOURS", apiError(w).Code)
	require.Contains(t, repo.byID, "theirs")
	assert.JSONEq(t, `{"customer_note":"keep"}`, string(repo.byID["theirs"].Content))
	assert.Equal(t, ok, do(r, user, "mine").Code)

	// The drafts' own rule, or owner/admin: any draft.
	own := iamRule(method)
	for name, c := range map[string]struct {
		token string
		perms grants
	}{
		"own rule": {user, grants{own: true}},
		"admin":    {roleToken(t, middleware.RoleCustomerAdmin), grants{}},
		"owner":    {roleToken(t, middleware.RoleCustomerOwner), grants{}},
	} {
		assert.Equal(t, ok, do(draftsRouter(t, fresh(), c.perms), c.token, "theirs").Code, name)
	}
}

func iamRule(method string) iamDomain.Rule {
	if method == http.MethodDelete {
		return "oms.sales_order_drafts.delete"
	}
	return "oms.sales_order_drafts.update"
}

// #231 follow-up: confirming a draft (POST /sales-orders with draft_id)
// removes it. Through the real routeAccess and role guard, "create
// orders" alone marks the request own-records-only (the use case then
// refuses a colleague's draft, TestCreateSalesOrder_ownRecordsOnly...);
// the drafts' delete rule, an owner or an admin confirm any draft.
func TestConfirmingADraft_ownDraftsOnlyWithoutTheDraftsDeleteRule(t *testing.T) {
	send := func(token string, perms grants) (int, bool) {
		r := gin.New()
		r.Use(middleware.JWT([]byte(routeTestSecret)))
		guard := middleware.NewRoleGuard(routeAccess, perms)
		r.Use(guard.Handler())
		var marked bool
		r.POST("/api/v1/sales-orders", func(c *gin.Context) {
			marked = tenant.OwnRecordsOnly(c.Request.Context())
			c.Status(http.StatusCreated)
		})
		guard.Load(r.Routes())
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-orders", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		r.ServeHTTP(w, req)
		return w.Code, marked
	}
	user := roleToken(t, middleware.RoleCustomerUser)

	code, marked := send(user, grants{"oms.sales_orders.create": true})
	require.Equal(t, http.StatusCreated, code)
	assert.True(t, marked, `"create orders" alone: one's own drafts only`)

	for name, c := range map[string]struct {
		token string
		perms grants
	}{
		"drafts' delete rule": {user, grants{"oms.sales_orders.create": true, "oms.sales_order_drafts.delete": true}},
		"admin":               {roleToken(t, middleware.RoleCustomerAdmin), grants{}},
		"owner":               {roleToken(t, middleware.RoleCustomerOwner), grants{}},
	} {
		code, marked := send(c.token, c.perms)
		require.Equal(t, http.StatusCreated, code, name)
		assert.False(t, marked, "%s: any draft", name)
	}
}

// Every OwnRecordUnless route is a guarded write, and its rules are rules
// an owner can grant.
func TestOwnRecordUnlessNamesRealRulesAndRoutes(t *testing.T) {
	rules := routeAccess.Rules(testRouter(t).Routes())
	grantable := map[iamDomain.Rule]bool{}
	for _, rule := range rules {
		grantable[rule] = true
	}
	require.NotEmpty(t, routeAccess.OwnRecordUnless)
	for route, anyRecord := range routeAccess.OwnRecordUnless {
		_, guarded := rules[route]
		assert.True(t, guarded, "%s is not a guarded write route", route)
		for _, rule := range anyRecord {
			assert.True(t, grantable[rule], "%s: %s is no route's rule", route, rule)
		}
	}
}
