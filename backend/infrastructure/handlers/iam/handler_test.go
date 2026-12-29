package iam_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	iamhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

const testSecret = "handler-test-secret"

// ── Stub use cases ────────────────────────────────────────────────────────────

type stubCreateGroup struct {
	out *iamDomain.Group
	err error
}

func (s *stubCreateGroup) Execute(_ context.Context, _ appiam.CreateGroupInput) (*iamDomain.Group, error) {
	return s.out, s.err
}

type stubUpdateGroup struct {
	out *iamDomain.Group
	err error
}

func (s *stubUpdateGroup) Execute(_ context.Context, _ appiam.UpdateGroupInput) (*iamDomain.Group, error) {
	return s.out, s.err
}

type stubDeleteGroup struct{ err error }

func (s *stubDeleteGroup) Execute(_ context.Context, _ string) error { return s.err }

type stubGetGroup struct {
	out *iamDomain.Group
	err error
}

func (s *stubGetGroup) Execute(_ context.Context, _ string) (*iamDomain.Group, error) {
	return s.out, s.err
}

type stubListGroups struct {
	out []iamDomain.Group
	err error
}

func (s *stubListGroups) Execute(_ context.Context) ([]iamDomain.Group, error) {
	return s.out, s.err
}

type stubAddMember struct{ err error }

func (s *stubAddMember) Execute(_ context.Context, _ appiam.AddUserToGroupInput) error { return s.err }

type stubRemoveMember struct{ err error }

func (s *stubRemoveMember) Execute(_ context.Context, _ appiam.RemoveUserFromGroupInput) error {
	return s.err
}

type stubListMembers struct {
	out []string
	err error
}

func (s *stubListMembers) Execute(_ context.Context, _ string) ([]string, error) {
	return s.out, s.err
}

type stubAssignPermission struct{ err error }

func (s *stubAssignPermission) Execute(_ context.Context, _ appiam.AssignPermissionInput) error {
	return s.err
}

type stubRevokePermission struct{ err error }

func (s *stubRevokePermission) Execute(_ context.Context, _ appiam.RevokePermissionInput) error {
	return s.err
}

type stubListGroupPermissions struct {
	out []iamDomain.Rule
	err error
}

func (s *stubListGroupPermissions) Execute(_ context.Context, _ string) ([]iamDomain.Rule, error) {
	return s.out, s.err
}

type stubUserEffectivePermissions struct {
	out    []iamDomain.Rule
	err    error
	userID string // the user the rules were asked for
}

func (s *stubUserEffectivePermissions) Execute(_ context.Context, userID string) ([]iamDomain.Rule, error) {
	s.userID = userID
	return s.out, s.err
}

type stubListUserActivities struct {
	out []omsDomain.SalesOrderActivity
	err error
}

func (s *stubListUserActivities) Execute(_ context.Context, _ string) ([]omsDomain.SalesOrderActivity, error) {
	return s.out, s.err
}

// ── Test helpers ──────────────────────────────────────────────────────────────

func adminToken(t *testing.T) string {
	t.Helper()
	return tokenFor(t, "00000000-0000-4000-8000-000000000001", middleware.RoleCustomerOwner)
}

func tokenFor(t *testing.T, userID string, role middleware.Role) string {
	t.Helper()
	claims := middleware.Claims{
		UserID:   userID,
		TenantID: "00000000-0000-4000-8000-0000000000a1",
		Role:     role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(testSecret))
	require.NoError(t, err)
	return s
}

func newTestRouter(h *iamhandler.Handler) *gin.Engine {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.Use(middleware.ErrorHandler())
	v1 := r.Group("/api/v1")
	iamhandler.RegisterHandler(v1, h)
	return r
}

func do(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Authorization", "Bearer "+adminToken(t))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func sampleGroup() *iamDomain.Group {
	return &iamDomain.Group{
		ID:          "group-uuid-1",
		TenantID:    "00000000-0000-4000-8000-0000000000a1",
		Name:        "Editors",
		Description: "Can edit products",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
}

// ── Tests: groups CRUD ────────────────────────────────────────────────────────

func TestCreateGroup_201(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{out: sampleGroup()},
		&stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups",
		map[string]string{"name": "Editors", "description": "Can edit"})
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestCreateGroup_422_missing_name(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups",
		map[string]string{"description": "no name"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestCreateGroup_409_name_taken(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{err: iamDomain.ErrGroupNameTaken},
		&stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups",
		map[string]string{"name": "Editors"})
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestGetGroup_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{},
		&stubGetGroup{out: sampleGroup()},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/groups/group-uuid-1", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestGetGroup_404(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{},
		&stubGetGroup{err: iamDomain.ErrGroupNotFound},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/groups/missing", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListGroups_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{out: []iamDomain.Group{*sampleGroup()}},
		&stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/groups", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestUpdateGroup_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{},
		&stubUpdateGroup{out: sampleGroup()},
		&stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPatch, "/api/v1/iam/groups/group-uuid-1",
		map[string]string{"name": "Editors v2"})
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestDeleteGroup_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/group-uuid-1", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestDeleteGroup_404(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{},
		&stubDeleteGroup{err: iamDomain.ErrGroupNotFound},
		&stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/missing", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// ── Tests: members ────────────────────────────────────────────────────────────

func TestAddMember_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups/g1/members",
		map[string]string{"user_id": "00000000-0000-4000-8000-000000000042"})
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAddMember_409_already_member(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{},
		&stubAddMember{err: iamDomain.ErrAlreadyMember},
		&stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups/g1/members",
		map[string]string{"user_id": "00000000-0000-4000-8000-000000000042"})
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestRemoveMember_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/g1/members/user-42", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRemoveMember_422_not_member(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{},
		&stubRemoveMember{err: iamDomain.ErrNotMember},
		&stubListMembers{}, &stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/g1/members/user-99", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestListMembers_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{out: []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"}},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/groups/g1/members", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

// ── Tests: permissions ────────────────────────────────────────────────────────

func TestAssignPermission_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups/g1/permissions",
		map[string]string{"rule": "pms.product.create"})
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAssignPermission_422_invalid_rule(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{err: iamDomain.ErrPermissionInvalid},
		&stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodPost, "/api/v1/iam/groups/g1/permissions",
		map[string]string{"rule": "bad-rule"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestRevokePermission_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/g1/permissions/pms.product.create", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRevokePermission_404_not_assigned(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{},
		&stubRevokePermission{err: iamDomain.ErrPermissionNotAssigned},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodDelete, "/api/v1/iam/groups/g1/permissions/pms.product.create", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListGroupPermissions_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{out: []iamDomain.Rule{"pms.product.create"}},
		&stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/groups/g1/permissions", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestUserEffectivePermissions_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{},
		&stubUserEffectivePermissions{out: []iamDomain.Rule{"pms.product.create", "oms.order.read"}},
		&stubListUserActivities{},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/users/user-1/permissions", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestListUserActivities_200(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{out: []omsDomain.SalesOrderActivity{
			{ID: "a-1", SalesOrderID: "so-1", UserID: "00000000-0000-4000-8000-000000000001", ActivityType: "myparcel_shipment_created", Summary: "Shipment created", Metadata: []byte(`{}`)},
		}},
	)
	w := do(t, newTestRouter(h), http.MethodGet, "/api/v1/iam/users/user-1/activities", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "myparcel_shipment_created")
}

// ── Tests: auth ───────────────────────────────────────────────────────────────

func TestIAM_401_no_token(t *testing.T) {
	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	r := newTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/iam/groups", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestIAM_403_insufficient_role(t *testing.T) {
	claims := middleware.Claims{
		UserID:   "00000000-0000-4000-8000-000000000001",
		TenantID: "00000000-0000-4000-8000-0000000000a1",
		Role:     middleware.RoleCustomerUser,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(testSecret))
	require.NoError(t, err)

	h := iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	)
	r := newTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/iam/groups", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// ── Tests: the rules an owner can grant (#208) ───────────────────────────────

type stubCatalogue []iamDomain.RuleInfo

func (s stubCatalogue) Catalogue() []iamDomain.RuleInfo { return s }

func (stubCatalogue) OwnerOnlyRules() []iamDomain.Rule {
	return []iamDomain.Rule{"settings.tenant.update"}
}

var catalogue = stubCatalogue{
	{Rule: "contacts.customer_shipping_addresses.delete", Routes: []string{"DELETE /api/v1/customers/:id/shipping-addresses/:addressId"}},
	{Rule: "contacts.customers.delete", Routes: []string{"DELETE /api/v1/customers/:id"}},
	{Rule: "oms.line_item.refund", Routes: []string{}},
}

func catalogueHandler(assign *stubAssignPermission) *iamhandler.Handler {
	return iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{},
		&stubListMembers{}, assign, &stubRevokePermission{},
		&stubListGroupPermissions{}, &stubUserEffectivePermissions{},
		&stubListUserActivities{},
	).WithRuleCatalogue(catalogue)
}

func TestListPermissionRules_200(t *testing.T) {
	w := do(t, newTestRouter(catalogueHandler(&stubAssignPermission{})), http.MethodGet, "/api/v1/iam/permission-rules", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Data struct {
			Rules []struct {
				Rule   string   `json:"rule"`
				Routes []string `json:"routes"`
			} `json:"rules"`
			OwnerOnly []string `json:"owner_only"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []string{"settings.tenant.update"}, body.Data.OwnerOnly,
		"the rules not offered because only owners and admins make their writes")
	require.Len(t, body.Data.Rules, 3)
	assert.Equal(t, "contacts.customer_shipping_addresses.delete", body.Data.Rules[0].Rule)
	assert.Equal(t, []string{"DELETE /api/v1/customers/:id/shipping-addresses/:addressId"}, body.Data.Rules[0].Routes)
	assert.Equal(t, []string{}, body.Data.Rules[2].Routes, "a use case's own rule lists no route")
}

func TestListPermissionRules_403_forCustomerUser(t *testing.T) {
	r := newTestRouter(catalogueHandler(&stubAssignPermission{}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/iam/permission-rules", nil)
	claims := middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: middleware.RoleCustomerUser,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestAssignGroupPermission_knownRule_200(t *testing.T) {
	w := do(t, newTestRouter(catalogueHandler(&stubAssignPermission{})), http.MethodPost,
		"/api/v1/iam/groups/group-uuid-1/permissions", map[string]string{"rule": "oms.line_item.refund"})
	assert.Equal(t, http.StatusOK, w.Code)
}

// The free-text example used to be pms.product.create, which no route
// checks: such a rule granted nothing. It is refused now.
func TestAssignGroupPermission_unknownRule_422(t *testing.T) {
	w := do(t, newTestRouter(catalogueHandler(&stubAssignPermission{})), http.MethodPost,
		"/api/v1/iam/groups/group-uuid-1/permissions", map[string]string{"rule": "pms.product.create"})
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "IAM_PERMISSION_UNKNOWN")
}

// ── Tests: own rules (/iam/me/permissions) ────────────────────────────────────

func doAs(t *testing.T, r *gin.Engine, token, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func permsHandler(perms *stubUserEffectivePermissions) *iamhandler.Handler {
	return iamhandler.NewHandler(
		&stubCreateGroup{}, &stubUpdateGroup{}, &stubDeleteGroup{}, &stubGetGroup{},
		&stubListGroups{}, &stubAddMember{}, &stubRemoveMember{}, &stubListMembers{},
		&stubAssignPermission{}, &stubRevokePermission{},
		&stubListGroupPermissions{}, perms,
		&stubListUserActivities{},
	)
}

// A read-only user reads their own rules, taken from the token's user, so
// the admin can show exactly the actions those rules grant (#207).
func TestMyPermissions_200_customer_user_reads_own_rules(t *testing.T) {
	perms := &stubUserEffectivePermissions{out: []iamDomain.Rule{"contacts.customers.create"}}
	r := newTestRouter(permsHandler(perms))

	w := doAs(t, r, tokenFor(t, "00000000-0000-4000-8000-000000000007", middleware.RoleCustomerUser), "/api/v1/iam/me/permissions")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "00000000-0000-4000-8000-000000000007", perms.userID)
	assert.JSONEq(t, `{"data":{"permissions":["contacts.customers.create"]},"error":null}`, w.Body.String())
}

func TestMyPermissions_200_every_role(t *testing.T) {
	for _, role := range []middleware.Role{
		middleware.RoleCustomerUser, middleware.RoleCustomerAdmin,
		middleware.RoleCustomerOwner, middleware.RoleSuperAdmin,
	} {
		perms := &stubUserEffectivePermissions{}
		w := doAs(t, newTestRouter(permsHandler(perms)), tokenFor(t, "00000000-0000-4000-8000-000000000001", role), "/api/v1/iam/me/permissions")
		assert.Equal(t, http.StatusOK, w.Code, role)
		assert.JSONEq(t, `{"data":{"permissions":[]},"error":null}`, w.Body.String(), role)
	}
}

func TestMyPermissions_401_no_token(t *testing.T) {
	r := newTestRouter(permsHandler(&stubUserEffectivePermissions{}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/iam/me/permissions", nil))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// Another user's rules stay admin-only -- the user's own id by path too:
// a read-only user reads their rules only through /me.
func TestUserPermissions_403_customer_user(t *testing.T) {
	for _, id := range []string{"someone-else", "00000000-0000-4000-8000-000000000007"} {
		perms := &stubUserEffectivePermissions{out: []iamDomain.Rule{"contacts.customers.create"}}
		w := doAs(t, newTestRouter(permsHandler(perms)), tokenFor(t, "00000000-0000-4000-8000-000000000007", middleware.RoleCustomerUser),
			"/api/v1/iam/users/"+id+"/permissions")
		assert.Equal(t, http.StatusForbidden, w.Code, id)
		assert.Empty(t, perms.userID, "rules must not be read")
	}
}
