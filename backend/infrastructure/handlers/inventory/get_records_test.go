package inventory_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninventory "github.com/adirkuhn/commerceos/api/inventory"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	inventoryhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/inventory"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubGetWarehouse struct {
	out   *invDomain.Warehouse
	err   error
	gotID string
}

func (s *stubGetWarehouse) Execute(_ context.Context, id string) (*invDomain.Warehouse, error) {
	s.gotID = id
	return s.out, s.err
}

type stubGetBatch struct {
	out   *invDomain.Batch
	err   error
	gotID string
}

func (s *stubGetBatch) Execute(_ context.Context, id string) (*invDomain.Batch, error) {
	s.gotID = id
	return s.out, s.err
}

// recordStubs are the one-record reads (hover cards); every other use case
// is a no-op stub.
type recordStubs struct {
	getWarehouse stubGetWarehouse
	getBatch     stubGetBatch
}

func newRecordHandler(s *recordStubs) *inventoryhandler.Handler {
	return inventoryhandler.NewHandler(
		&stubListWarehouses{}, &stubCreateWarehouse{}, &stubUpdateWarehouse{}, &stubDeleteWarehouse{},
		&stubCreateBatch{}, &stubUpdateBatch{}, &stubDeleteBatch{}, &stubListBatches{},
		&stubGetSKUStockLevel{}, &stubRecordStockMovement{}, &stubRecordRecount{}, &stubTransferStock{}, &stubSplitCaseIntoUnits{}, &stubPortionFromBulk{}, &stubMarkDamagedOrLost{},
		&stubListExpiringBatches{}, &stubListStockMovements{}, &stubReceiveStock{},
		&stubListPendingExpiredBatches{}, &stubWriteOffExpiredBatch{}, &stubExtendBatchExpiry{}, &stubDismissExpiredBatch{},
		&stubListBatchMovements{},
		&stubDiscardBatch{}, &stubListDiscards{},
		&s.getWarehouse, &s.getBatch,
	)
}

const recordJWTSecret = "s"

// newSecuredRecordRouter mounts the inventory routes behind the JWT check,
// as cmd/api does (inventory reads have no role or module limit).
func newSecuredRecordRouter(s *recordStubs) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(recordJWTSecret)))
	geninventory.RegisterHandlers(g, newRecordHandler(s))
	return r
}

func recordBearer(t *testing.T, role middleware.Role) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(recordJWTSecret))
	require.NoError(t, err)
	return "Bearer " + tok
}

func getRecord(r *gin.Engine, path, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const warehousePath = "/api/v1/inventory/warehouses/w-1"

func TestGetWarehouseHandler_returnsTheWarehouse(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := &recordStubs{getWarehouse: stubGetWarehouse{out: &invDomain.Warehouse{
		ID: "w-1", TenantID: "t-1", Name: "Main store", Address1: "Example street 1", City: "Utrecht", Zip: "1234 AB", Country: "NL",
		Active: true, CreatedAt: at, UpdatedAt: at,
	}}}

	w := getRecord(newTestRouter(newRecordHandler(s)), warehousePath, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "w-1", s.getWarehouse.gotID)
	assert.JSONEq(t, `{"data":{"id":"w-1","tenant_id":"t-1","name":"Main store","address1":"Example street 1","address2":"","city":"Utrecht",
		"province":"","zip":"1234 AB","country":"NL","phone":"","active":true,"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T09:00:00Z"}}`, w.Body.String())
}

func TestGetWarehouseHandler_unknownWarehouseIs404(t *testing.T) {
	s := &recordStubs{getWarehouse: stubGetWarehouse{err: invDomain.ErrWarehouseNotFound}}

	w := getRecord(newTestRouter(newRecordHandler(s)), warehousePath, "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "WAREHOUSE_NOT_FOUND")
}

func TestGetWarehouseHandler_otherErrorsAre500(t *testing.T) {
	s := &recordStubs{getWarehouse: stubGetWarehouse{err: errors.New("db down")}}

	w := getRecord(newTestRouter(newRecordHandler(s)), warehousePath, "")

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
}

func TestGetWarehouseHandler_needsAToken(t *testing.T) {
	s := &recordStubs{getWarehouse: stubGetWarehouse{out: &invDomain.Warehouse{ID: "w-1"}}}

	w := getRecord(newSecuredRecordRouter(s), warehousePath, "")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, s.getWarehouse.gotID)
}

// Like the warehouse list, any signed-in role may read one warehouse: no
// role is refused (403).
func TestGetWarehouseHandler_isOpenToEveryRole(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleCustomerAdmin, middleware.RoleCustomerOwner} {
		s := &recordStubs{getWarehouse: stubGetWarehouse{out: &invDomain.Warehouse{ID: "w-1"}}}

		w := getRecord(newSecuredRecordRouter(s), warehousePath, recordBearer(t, role))

		assert.Equal(t, http.StatusOK, w.Code, role)
	}
}

const batchPath = "/api/v1/inventory/batches/b-1"

func TestGetBatchHandler_returnsTheBatchWithWhatIsLeft(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	expiry := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	s := &recordStubs{getBatch: stubGetBatch{out: &invDomain.Batch{
		ID: "b-1", TenantID: "t-1", SKUID: "sku-1", WarehouseID: "w-1", LotNumber: "L-42", ExpiryDate: &expiry,
		ReceivedAt: at, CreatedAt: at, UpdatedAt: at, Quantity: 7,
	}}}

	w := getRecord(newTestRouter(newRecordHandler(s)), batchPath, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "b-1", s.getBatch.gotID)
	assert.JSONEq(t, `{"data":{"id":"b-1","tenant_id":"t-1","sku_id":"sku-1","warehouse_id":"w-1","lot_number":"L-42","expiry_date":"2027-03-01",
		"received_at":"2026-12-01T09:00:00Z","created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T09:00:00Z","quantity":7,"is_general_ledger":false}}`, w.Body.String())
}

func TestGetBatchHandler_unknownBatchIs404(t *testing.T) {
	s := &recordStubs{getBatch: stubGetBatch{err: invDomain.ErrBatchNotFound}}

	w := getRecord(newTestRouter(newRecordHandler(s)), batchPath, "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "BATCH_NOT_FOUND")
}

func TestGetBatchHandler_otherErrorsAre500(t *testing.T) {
	s := &recordStubs{getBatch: stubGetBatch{err: errors.New("db down")}}

	w := getRecord(newTestRouter(newRecordHandler(s)), batchPath, "")

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
}

func TestGetBatchHandler_needsAToken(t *testing.T) {
	s := &recordStubs{getBatch: stubGetBatch{out: &invDomain.Batch{ID: "b-1"}}}

	w := getRecord(newSecuredRecordRouter(s), batchPath, "")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, s.getBatch.gotID)
}

// Like a SKU's batch list, any signed-in role may read one batch.
func TestGetBatchHandler_isOpenToEveryRole(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleCustomerAdmin, middleware.RoleCustomerOwner} {
		s := &recordStubs{getBatch: stubGetBatch{out: &invDomain.Batch{ID: "b-1"}}}

		w := getRecord(newSecuredRecordRouter(s), batchPath, recordBearer(t, role))

		assert.Equal(t, http.StatusOK, w.Code, role)
	}
}
