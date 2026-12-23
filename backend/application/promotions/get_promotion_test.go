package promotions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	apppromotions "github.com/adirkuhn/commerceos/application/promotions"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
)

func TestGetPromotion_returnsPromotionAndLinesWithSKUCode(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1", Name: "Summer"}}
	lineRepo := &stubPromotionSKURepo{listResult: []promotionsDomain.PromotionSKU{
		{ID: "line-1", PromotionID: "promo-1", SKUID: "sku-1", DiscountType: promotionsDomain.PromotionTypePercentage, DiscountValue: 1000},
	}}
	skuLookup := &stubSKUExistenceChecker{findResult: &pmsDomain.SKU{ID: "sku-1", SKUCode: "ACAI-1L"}}
	uc := apppromotions.NewGetPromotionUseCase(newMockGormDB(t), promoRepo, lineRepo, skuLookup)

	result, err := uc.Execute(context.Background(), "promo-1")

	require.NoError(t, err)
	require.Equal(t, "Summer", result.Promotion.Name)
	require.Len(t, result.Lines, 1)
	require.Equal(t, "sku-1", result.Lines[0].SKUID)
	require.Equal(t, "ACAI-1L", result.Lines[0].SKUCode)
}

// The form previews each line's resulting price from the SKU's regular and
// cost price (#285), so Get carries them with the line.
func TestGetPromotion_linesCarrySKUPrices(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1"}}
	lineRepo := &stubPromotionSKURepo{listResult: []promotionsDomain.PromotionSKU{{ID: "line-1", SKUID: "sku-1"}}}
	cost := int64(450)
	skuLookup := &stubSKUExistenceChecker{findResult: &pmsDomain.SKU{ID: "sku-1", PriceMinorUnits: 1199, CostPriceMinorUnits: &cost, CurrencyCode: "EUR"}}
	uc := apppromotions.NewGetPromotionUseCase(newMockGormDB(t), promoRepo, lineRepo, skuLookup)

	result, err := uc.Execute(context.Background(), "promo-1")

	require.NoError(t, err)
	require.Equal(t, int64(1199), *result.Lines[0].RegularPriceMinorUnits)
	require.Equal(t, int64(450), *result.Lines[0].CostPriceMinorUnits)
	require.Equal(t, "EUR", result.Lines[0].CurrencyCode)
}

func TestGetPromotion_blankSKUCodeWhenSKUSinceDeleted(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1", Name: "Summer"}}
	lineRepo := &stubPromotionSKURepo{listResult: []promotionsDomain.PromotionSKU{
		{ID: "line-1", PromotionID: "promo-1", SKUID: "sku-deleted", DiscountType: promotionsDomain.PromotionTypePercentage, DiscountValue: 1000},
	}}
	skuLookup := &stubSKUExistenceChecker{findErr: pmsDomain.ErrSKUNotFound}
	uc := apppromotions.NewGetPromotionUseCase(newMockGormDB(t), promoRepo, lineRepo, skuLookup)

	result, err := uc.Execute(context.Background(), "promo-1")

	require.NoError(t, err)
	require.Equal(t, "", result.Lines[0].SKUCode)
	require.Nil(t, result.Lines[0].RegularPriceMinorUnits, "unknown, not zero")
	require.Nil(t, result.Lines[0].CostPriceMinorUnits)
}

func TestGetPromotion_propagatesNotFound(t *testing.T) {
	promoRepo := &stubPromotionRepo{}
	uc := apppromotions.NewGetPromotionUseCase(newMockGormDB(t), promoRepo, &stubPromotionSKURepo{}, &stubSKUExistenceChecker{})

	_, err := uc.Execute(context.Background(), "missing")

	require.Error(t, err)
	require.True(t, errors.Is(err, promotionsDomain.ErrPromotionNotFound))
}
