package oms_test

import (
	"context"
	"testing"
	"time"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The resolution chain itself is covered by the ResolvePickScanCode tests
// (shared scanCodeResolver); these cover the packing session gate.

func newResolvePack(t *testing.T, session *omsDomain.PackingSession, skuRepo *stubSKURepo) *appoms.ResolvePackScanCodeUseCase {
	return appoms.NewResolvePackScanCodeUseCase(newMockGormDB(t), &stubPackingSessionRepo{findByIDResult: session}, &stubSalesOrderLineItemRepo{},
		skuRepo, &stubBarcodeAliasRepo{}, &stubScaleCodeAliasRepo{}, &stubVariantRepoForPicking{}, &stubProductRepoForPicking{})
}

func TestResolvePackScanCode_resolvesByBarcode(t *testing.T) {
	uc := newResolvePack(t, &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1", Status: omsDomain.PackingSessionStatusInProgress},
		&stubSKURepo{byBarcode: map[string]*pmsDomain.SKU{"BAR-1": {ID: "sku-1", VariantID: "var-1"}}})

	result, err := uc.Execute(context.Background(), "session-1", "BAR-1")

	require.NoError(t, err)
	assert.Equal(t, "sku-1", result.SKUID)
	assert.NotEmpty(t, result.ProductName)
}

// #335: an item added with a price starts from what the SKU sells for
// today -- its sale price while the sale runs, else its price.
func TestResolvePackScanCode_givesTheSellingPrice(t *testing.T) {
	sale, tomorrow, yesterday := int64(299), time.Now().AddDate(0, 0, 1), time.Now().AddDate(0, 0, -2)
	for name, c := range map[string]struct {
		sku  pmsDomain.SKU
		want int64
	}{
		"price":        {pmsDomain.SKU{ID: "sku-1", VariantID: "var-1", PriceMinorUnits: 399}, 399},
		"running sale": {pmsDomain.SKU{ID: "sku-1", VariantID: "var-1", PriceMinorUnits: 399, SalePriceMinorUnits: &sale, SaleEndDate: &tomorrow}, 299},
		"ended sale":   {pmsDomain.SKU{ID: "sku-1", VariantID: "var-1", PriceMinorUnits: 399, SalePriceMinorUnits: &sale, SaleEndDate: &yesterday}, 399},
	} {
		sku := c.sku
		uc := newResolvePack(t, &omsDomain.PackingSession{ID: "session-1", SalesOrderID: "order-1", Status: omsDomain.PackingSessionStatusInProgress},
			&stubSKURepo{byBarcode: map[string]*pmsDomain.SKU{"BAR-1": &sku}})
		result, err := uc.Execute(context.Background(), "session-1", "BAR-1")
		require.NoError(t, err, name)
		assert.Equal(t, c.want, result.PriceMinorUnits, name)
	}
}

func TestResolvePackScanCode_rejectsWhenSessionNotActive(t *testing.T) {
	uc := newResolvePack(t, &omsDomain.PackingSession{ID: "session-1", Status: omsDomain.PackingSessionStatusCompleted}, &stubSKURepo{})

	_, err := uc.Execute(context.Background(), "session-1", "BAR-1")

	assert.ErrorIs(t, err, omsDomain.ErrPackingSessionNotActive)
}

func TestResolvePackScanCode_rejectsEmptyCode(t *testing.T) {
	uc := newResolvePack(t, nil, &stubSKURepo{})

	_, err := uc.Execute(context.Background(), "session-1", "  ")

	assert.ErrorIs(t, err, omsDomain.ErrPackScanCodeOrSKURequired)
}
