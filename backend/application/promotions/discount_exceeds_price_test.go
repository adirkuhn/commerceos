package promotions_test

import (
	"context"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/stretchr/testify/require"

	apppromotions "github.com/adirkuhn/commerceos/application/promotions"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
)

// A fixed_amount discount of the whole regular price or more would sell the
// SKU for the 1-cent floor -- almost certainly a fixed_price meant as an
// amount off (#285), so it is refused rather than clamped.
func amountOffLine(value int64) apppromotions.PromotionLineInput {
	return apppromotions.PromotionLineInput{SKUID: "sku-1", DiscountType: promotionsDomain.PromotionTypeFixedAmount, DiscountValue: value}
}

func pricedSKU(regular int64) *stubSKUExistenceChecker {
	return &stubSKUExistenceChecker{findResult: &pmsDomain.SKU{ID: "sku-1", SKUCode: "ACAI-1", PriceMinorUnits: regular}}
}

func TestCreatePromotion_refusesAmountOffOfWholePriceOrMore(t *testing.T) {
	for _, value := range []int64{1199, 1500} {
		uc := apppromotions.NewCreatePromotionUseCase(newMockGormDB(t), &stubPromotionRepo{}, &stubPromotionSKURepo{}, pricedSKU(1199), &stubSKUBatchLister{}, &eventrecordtest.Outbox{})

		_, err := uc.Execute(context.Background(), apppromotions.CreatePromotionInput{
			Name: "Promo", Type: promotionsDomain.PromotionTypeFixedAmount, StartsAt: time.Now(), Lines: []apppromotions.PromotionLineInput{amountOffLine(value)},
		})

		require.ErrorIs(t, err, promotionsDomain.ErrPromotionDiscountExceedsPrice, "value %d", value)
	}
}

func TestCreatePromotion_acceptsAmountOffBelowPrice(t *testing.T) {
	uc := apppromotions.NewCreatePromotionUseCase(newMockGormDB(t), &stubPromotionRepo{}, &stubPromotionSKURepo{}, pricedSKU(1199), &stubSKUBatchLister{}, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), apppromotions.CreatePromotionInput{
		Name: "Promo", Type: promotionsDomain.PromotionTypeFixedAmount, StartsAt: time.Now(), Lines: []apppromotions.PromotionLineInput{amountOffLine(1198)},
	})

	require.NoError(t, err)
}

func TestUpdatePromotion_refusesAmountOffOfWholePriceOrMore(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1"}}
	lineRepo := &stubPromotionSKURepo{}
	uc := apppromotions.NewUpdatePromotionUseCase(newMockGormDBN(t, 2), promoRepo, lineRepo, pricedSKU(1199), &stubSKUBatchLister{}, &stubLineReverter{}, &eventrecordtest.Outbox{})

	in := updateInput(amountOffLine(1199))
	_, err := uc.Execute(context.Background(), in)

	require.ErrorIs(t, err, promotionsDomain.ErrPromotionDiscountExceedsPrice)
	require.Empty(t, promoRepo.updated)
}
