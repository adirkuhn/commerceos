package journal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appstockbooks "github.com/adirkuhn/commerceos/application/stockbooks"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const stockAccount = "11111111-1111-1111-1111-111111111111"

type fakeStock struct {
	settings appstockbooks.Settings
	from     time.Time
	picks    map[ledger.Role]string
	disabled bool
	counter  string
	err      error
}

func (f *fakeStock) Get(context.Context) (appstockbooks.Settings, error) { return f.settings, f.err }
func (f *fakeStock) Enable(_ context.Context, from time.Time, picks map[ledger.Role]string) (appstockbooks.Settings, error) {
	f.from, f.picks = from, picks
	s := f.settings
	s.From = &from
	return s, f.err
}
func (f *fakeStock) Disable(context.Context) (appstockbooks.Settings, error) {
	f.disabled = true
	return f.settings, f.err
}
func (f *fakeStock) Opening(context.Context) (stockbooks.Valuation, error) {
	c := int64(250)
	return stockbooks.Value(time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC),
		[]stockbooks.Row{{SKUID: "a", Quantity: 4, UnitCost: &c}, {SKUID: "b", Quantity: 1}}, nil), f.err
}
func (f *fakeStock) PostOpening(_ context.Context, counter string) (*journal.Entry, error) {
	f.counter = counter
	if f.err != nil {
		return nil, f.err
	}
	return &journal.Entry{ID: "22222222-2222-2222-2222-222222222222"}, nil
}

func stockRouter(s *fakeStock) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(&fakeSvc{}, &fakePosting{}, &fakePeriods{}).WithStock(s))
	return r
}

func TestStockBooks_getListsEveryRole(t *testing.T) {
	s := &fakeStock{settings: appstockbooks.Settings{Ledger: true, Accounts: map[ledger.Role]appstockbooks.Account{
		ledger.RoleStock: {ID: stockAccount, Code: "3000", Name: "Stock"}}}}
	w := do(t, stockRouter(s), http.MethodGet, "/api/v1/stock-books", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			Enabled  bool
			Accounts []struct {
				Role      string
				AccountID *string `json:"account_id"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.False(t, body.Data.Enabled)
	require.Len(t, body.Data.Accounts, 5)
	assert.Equal(t, "stock", body.Data.Accounts[0].Role)
	assert.Equal(t, stockAccount, *body.Data.Accounts[0].AccountID)
	assert.Nil(t, body.Data.Accounts[1].AccountID)
}

func TestStockBooks_startAndStop(t *testing.T) {
	s := &fakeStock{settings: appstockbooks.Settings{Ledger: true}}
	r := stockRouter(s)
	w := do(t, r, http.MethodPut, "/api/v1/stock-books", map[string]any{"enabled": true, "from": "2026-07-01",
		"accounts": map[string]string{"cost_of_sales": stockAccount}}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), s.from)
	assert.Equal(t, map[ledger.Role]string{ledger.RoleCostOfSales: stockAccount}, s.picks)

	w = do(t, r, http.MethodPut, "/api/v1/stock-books", map[string]any{"enabled": true}, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	w = do(t, r, http.MethodPut, "/api/v1/stock-books", map[string]any{"enabled": false}, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, s.disabled)

	w = do(t, r, http.MethodPut, "/api/v1/stock-books", map[string]any{"enabled": false}, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestStockBooks_errors(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{ledger.ErrNotSetUp, http.StatusConflict},
		{stockbooks.ErrFromLocked, http.StatusUnprocessableEntity},
		{ledger.ErrStockAccountTaken, http.StatusUnprocessableEntity},
	}
	for _, c := range cases {
		w := do(t, stockRouter(&fakeStock{err: c.err}), http.MethodPut, "/api/v1/stock-books",
			map[string]any{"enabled": true, "from": "2026-07-01"}, middleware.RoleCustomerOwner)
		assert.Equal(t, c.code, w.Code, c.err.Error())
	}
}

func TestStockOpening(t *testing.T) {
	s := &fakeStock{}
	r := stockRouter(s)
	w := do(t, r, http.MethodGet, "/api/v1/stock-books/opening", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"date":"2026-06-30","total":1000,"skus":1,"unvalued":1}}`, w.Body.String())

	w = do(t, r, http.MethodPost, "/api/v1/stock-books/opening", map[string]any{"counter_account_id": stockAccount}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, stockAccount, s.counter)

	w = do(t, stockRouter(&fakeStock{err: stockbooks.ErrNotOn}), http.MethodGet, "/api/v1/stock-books/opening", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusConflict, w.Code)
	w = do(t, stockRouter(&fakeStock{err: stockbooks.ErrOpeningNothing}), http.MethodPost, "/api/v1/stock-books/opening",
		map[string]any{"counter_account_id": stockAccount}, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
