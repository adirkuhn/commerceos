package oms_test

import (
	"context"
	"errors"
	"testing"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetPackingSession_returnsSessionLineItemsAndScans(t *testing.T) {
	db := newMockGormDB(t)
	skuID := "sku-1"
	sessionRepo := &stubPackingSessionRepo{findByIDResult: &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1"}}
	lineItemRepo := &stubSalesOrderLineItemRepo{listBySalesOrder: []omsDomain.SalesOrderLineItem{{ID: "li-1", SKUID: &skuID, Quantity: 2}}}
	scanRepo := &stubPackScanRepo{listBySession: []omsDomain.PackScan{{ID: "scan-1", LineItemID: strPtrLI("li-1"), SKUID: skuID, Quantity: 1}}}
	uc := appoms.NewGetPackingSessionUseCase(db, sessionRepo, lineItemRepo, scanRepo, &stubSKURepo{}, &stubVariantRepoForPicking{}, &stubSKUDisplayLister{})

	detail, err := uc.Execute(context.Background(), "session-1")

	require.NoError(t, err)
	assert.Equal(t, "session-1", detail.Session.ID)
	require.Len(t, detail.LineItems, 1)
	require.Len(t, detail.Scans, 1)
	assert.Equal(t, "scan-1", detail.Scans[0].ID)
}

func TestGetPackingSession_propagatesNotFound(t *testing.T) {
	db := newMockGormDB(t)
	sessionRepo := &stubPackingSessionRepo{findByIDErr: omsDomain.ErrPackingSessionNotFound}
	uc := appoms.NewGetPackingSessionUseCase(db, sessionRepo, &stubSalesOrderLineItemRepo{}, &stubPackScanRepo{}, &stubSKURepo{}, &stubVariantRepoForPicking{}, &stubSKUDisplayLister{})

	_, err := uc.Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, omsDomain.ErrPackingSessionNotFound)
}

// The SKU each scan puts in the box -- a substitute's or extra item's is on
// no order line -- comes with the session, loaded in one call.
func TestGetPackingSession_listsDisplayOfEveryScannedSKUOnce(t *testing.T) {
	db := newMockGormDB(t)
	sessionRepo := &stubPackingSessionRepo{findByIDResult: &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1"}}
	scanRepo := &stubPackScanRepo{listBySession: []omsDomain.PackScan{
		{ID: "scan-1", LineItemID: strPtrLI("li-1"), SKUID: "sku-a", ActionType: omsDomain.PackScanActionPack, Quantity: 1},
		{ID: "scan-2", LineItemID: strPtrLI("li-1"), SKUID: "sku-c", ActionType: omsDomain.PackScanActionSubstitute, Quantity: 3},
		{ID: "scan-3", LineItemID: strPtrLI("li-1"), SKUID: "sku-a", ActionType: omsDomain.PackScanActionPack, Quantity: 1},
	}}
	media := "media-c"
	displays := &stubSKUDisplayLister{result: []pmsDomain.SKUDisplay{
		{SKUID: "sku-a", SKUCode: "A-1", ProductID: "prod-a", ProductName: "Product A"},
		{SKUID: "sku-c", SKUCode: "C-1", ProductID: "prod-c", ProductName: "Product C", FeaturedMediaID: &media},
	}}
	uc := appoms.NewGetPackingSessionUseCase(db, sessionRepo, &stubSalesOrderLineItemRepo{}, scanRepo, &stubSKURepo{}, &stubVariantRepoForPicking{}, displays)

	detail, err := uc.Execute(context.Background(), "session-1")

	require.NoError(t, err)
	assert.Equal(t, [][]string{{"sku-a", "sku-c"}}, displays.calls)
	assert.Equal(t, displays.result, detail.SKUs)
}

func TestGetPackingSession_noScansLooksUpNothing(t *testing.T) {
	db := newMockGormDB(t)
	sessionRepo := &stubPackingSessionRepo{findByIDResult: &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1"}}
	displays := &stubSKUDisplayLister{}
	uc := appoms.NewGetPackingSessionUseCase(db, sessionRepo, &stubSalesOrderLineItemRepo{}, &stubPackScanRepo{}, &stubSKURepo{}, &stubVariantRepoForPicking{}, displays)

	detail, err := uc.Execute(context.Background(), "session-1")

	require.NoError(t, err)
	assert.Empty(t, displays.calls)
	assert.Empty(t, detail.SKUs)
}

func TestGetPackingSession_propagatesSKUDisplayError(t *testing.T) {
	db := newMockGormDB(t)
	sessionRepo := &stubPackingSessionRepo{findByIDResult: &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1"}}
	scanRepo := &stubPackScanRepo{listBySession: []omsDomain.PackScan{{ID: "scan-1", SKUID: "sku-a", Quantity: 1}}}
	boom := errors.New("boom")
	uc := appoms.NewGetPackingSessionUseCase(db, sessionRepo, &stubSalesOrderLineItemRepo{}, scanRepo, &stubSKURepo{}, &stubVariantRepoForPicking{}, &stubSKUDisplayLister{err: boom})

	_, err := uc.Execute(context.Background(), "session-1")

	assert.ErrorIs(t, err, boom)
}

type stubSKUDisplayLister struct {
	result []pmsDomain.SKUDisplay
	err    error
	calls  [][]string
}

func (s *stubSKUDisplayLister) ListDisplayByIDs(_ context.Context, ids []string) ([]pmsDomain.SKUDisplay, error) {
	s.calls = append(s.calls, ids)
	return s.result, s.err
}
