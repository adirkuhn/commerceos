package journal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/ledger"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type fakeRoles struct {
	list    []appbookkeeping.RoleStatus
	err     error
	gotRole ledger.Role
	gotID   string
}

func (f *fakeRoles) List(context.Context) ([]appbookkeeping.RoleStatus, error) { return f.list, f.err }
func (f *fakeRoles) Assign(_ context.Context, r ledger.Role, id string) (appbookkeeping.RoleStatus, error) {
	f.gotRole, f.gotID = r, id
	if f.err != nil {
		return appbookkeeping.RoleStatus{}, f.err
	}
	return appbookkeeping.RoleStatus{RoleInfo: ledger.RoleInfo{Role: r, Group: ledger.GroupCore},
		Account: &ledger.Account{ID: id, Code: "1310", Name: "Debtors 2"}}, nil
}

func rolesRouter(f *fakeRoles) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(&fakeSvc{}, &fakePosting{}, &fakePeriods{}).WithRoles(f))
	return r
}

func TestListLedgerRoles(t *testing.T) {
	f := &fakeRoles{list: []appbookkeeping.RoleStatus{
		{RoleInfo: ledger.RoleInfo{Role: ledger.RoleDebtors, Group: ledger.GroupCore}, Account: &ledger.Account{ID: "deb", Code: "1300", Name: "Debtors"}, InUse: true},
		{RoleInfo: ledger.RoleInfo{Role: ledger.RoleStock, Group: ledger.GroupStock}},
		{RoleInfo: ledger.RoleInfo{Role: ledger.RoleDepreciation, Group: ledger.GroupAssets}},
	}}
	w := do(t, rolesRouter(f), http.MethodGet, "/api/v1/ledger-roles", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data []struct {
			Role          string `json:"role"`
			Group         string `json:"group"`
			ProfitAndLoss bool   `json:"profit_and_loss"`
			InUse         bool   `json:"in_use"`
			Account       *struct {
				Code string `json:"code"`
			} `json:"account"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 3)
	assert.Equal(t, "1300", body.Data[0].Account.Code)
	assert.True(t, body.Data[0].InUse)
	assert.Nil(t, body.Data[1].Account, "missing")
	assert.Equal(t, "stock", body.Data[1].Group)
	assert.True(t, body.Data[2].ProfitAndLoss)
}

func TestAssignLedgerRole(t *testing.T) {
	f := &fakeRoles{}
	r := rolesRouter(f)
	w := do(t, r, http.MethodPut, "/api/v1/ledger-roles/debtors", map[string]any{"account_id": "deb2"}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, ledger.RoleDebtors, f.gotRole)
	assert.Equal(t, "deb2", f.gotID)

	w = do(t, r, http.MethodPut, "/api/v1/ledger-roles/debtors", map[string]any{"account_id": "deb2"}, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)

	for err, code := range map[error]int{
		ledger.ErrRoleUnknown: http.StatusNotFound, ledger.ErrRoleInUse: http.StatusConflict,
		ledger.ErrRoleAccountType: http.StatusUnprocessableEntity, ledger.ErrRoleAccountTaken: http.StatusUnprocessableEntity,
		ledger.ErrNotSetUp: http.StatusConflict,
	} {
		f.err = err
		w = do(t, r, http.MethodPut, "/api/v1/ledger-roles/debtors", map[string]any{"account_id": "x"}, middleware.RoleCustomerAdmin)
		assert.Equal(t, code, w.Code, err.Error())
	}
}
