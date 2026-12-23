package promotions_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppromotions "github.com/adirkuhn/commerceos/application/promotions"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
)

// stubLinePricer records the price changes an edit asks for, and whether
// the old lines were already deleted at the time (a revert after the delete
// would have lost the pre-promotion snapshot).
type stubLinePricer struct {
	lineRepo   *stubPromotionSKURepo
	reapplied  []reapplyCall
	reverted   []string
	afterWipe  []bool
	reapplyErr error
	revertErr  error
}

type reapplyCall struct {
	skuID      string
	previousID string
}

func (p *stubLinePricer) ReapplyInTx(_ context.Context, line, previous promotionsDomain.PromotionSKU) error {
	p.reapplied = append(p.reapplied, reapplyCall{line.SKUID, previous.ID})
	return p.reapplyErr
}

func (p *stubLinePricer) RevertInTx(_ context.Context, line promotionsDomain.PromotionSKU) error {
	p.reverted = append(p.reverted, line.ID)
	p.afterWipe = append(p.afterWipe, p.lineRepo != nil && len(p.lineRepo.deletedByPromotion) > 0)
	return p.revertErr
}

func liveAndIdleLines() []promotionsDomain.PromotionSKU {
	prev := int64(899)
	return []promotionsDomain.PromotionSKU{
		{ID: "live", PromotionID: "promo-1", SKUID: "sku-1", Applied: true, PreviousSalePriceMinorUnits: &prev},
		{ID: "idle", PromotionID: "promo-1", SKUID: "sku-2", Applied: false},
	}
}

func runningPromotion() *stubPromotionRepo {
	return &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1", Status: promotionsDomain.PromotionStatusActive}}
}

func updateInput(lines ...apppromotions.PromotionLineInput) apppromotions.UpdatePromotionInput {
	return apppromotions.UpdatePromotionInput{
		ID: "promo-1", Name: "Edited", Type: promotionsDomain.PromotionTypePercentage, StartsAt: time.Now().Add(-time.Hour),
		Status: promotionsDomain.PromotionStatusActive, Lines: lines,
	}
}

func pctLine(skuID string) apppromotions.PromotionLineInput {
	return apppromotions.PromotionLineInput{SKUID: skuID, DiscountType: promotionsDomain.PromotionTypePercentage, DiscountValue: 1500}
}

func newUpdateUC(t *testing.T, promoRepo *stubPromotionRepo, lineRepo *stubPromotionSKURepo, pricer *stubLinePricer) *apppromotions.UpdatePromotionUseCase {
	return apppromotions.NewUpdatePromotionUseCase(newMockGormDBN(t, 2), promoRepo, lineRepo, &stubSKUExistenceChecker{}, &stubSKUBatchLister{}, pricer, &eventrecordtest.Outbox{})
}

func TestUpdatePromotion_runningLineKeptIsReappliedNotReverted(t *testing.T) {
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
	pricer := &stubLinePricer{lineRepo: lineRepo}

	_, err := newUpdateUC(t, runningPromotion(), lineRepo, pricer).Execute(context.Background(), updateInput(pctLine("sku-1"), pctLine("sku-2")))

	require.NoError(t, err)
	assert.Empty(t, pricer.reverted, "the SKU never goes back to its old price in between")
	assert.Equal(t, []reapplyCall{{"sku-1", "live"}}, pricer.reapplied, "only the line that was live; sku-2 waits for the sweep")
}

func TestUpdatePromotion_liveLineRemovedIsRevertedBeforeTheLinesGo(t *testing.T) {
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
	pricer := &stubLinePricer{lineRepo: lineRepo}

	_, err := newUpdateUC(t, runningPromotion(), lineRepo, pricer).Execute(context.Background(), updateInput(pctLine("sku-2")))

	require.NoError(t, err)
	assert.Equal(t, []string{"live"}, pricer.reverted)
	assert.Equal(t, []bool{false}, pricer.afterWipe, "revert reads the snapshot before the lines are deleted")
	assert.Empty(t, pricer.reapplied)
}

func TestUpdatePromotion_promotionNoLongerRunningRevertsItsLiveLines(t *testing.T) {
	for name, in := range map[string]apppromotions.UpdatePromotionInput{
		"drafted": func() apppromotions.UpdatePromotionInput {
			in := updateInput(pctLine("sku-1"))
			in.Status = promotionsDomain.PromotionStatusDraft
			return in
		}(),
		"moved to the future": func() apppromotions.UpdatePromotionInput {
			in := updateInput(pctLine("sku-1"))
			in.StartsAt = time.Now().Add(24 * time.Hour)
			return in
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
			pricer := &stubLinePricer{lineRepo: lineRepo}

			_, err := newUpdateUC(t, runningPromotion(), lineRepo, pricer).Execute(context.Background(), in)

			require.NoError(t, err)
			assert.Equal(t, []string{"live"}, pricer.reverted)
			assert.Empty(t, pricer.reapplied)
		})
	}
}

func TestUpdatePromotion_priceFailureFailsTheEdit(t *testing.T) {
	boom := errors.New("price update failed")
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}

	_, err := newUpdateUC(t, runningPromotion(), lineRepo, &stubLinePricer{lineRepo: lineRepo, reapplyErr: boom}).Execute(context.Background(), updateInput(pctLine("sku-1")))

	require.ErrorIs(t, err, boom)
}

func TestUpdatePromotion_invalidLinesNeverTouchPrices(t *testing.T) {
	promoRepo := runningPromotion()
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
	pricer := &stubLinePricer{lineRepo: lineRepo}

	_, err := newUpdateUC(t, promoRepo, lineRepo, pricer).Execute(context.Background(), updateInput(pctLine("sku-1"), pctLine("sku-1")))

	require.ErrorIs(t, err, promotionsDomain.ErrDuplicatePromotionSKU)
	assert.Empty(t, pricer.reverted)
	assert.Empty(t, pricer.reapplied)
	assert.Empty(t, promoRepo.updated)
}

// End to end through the real LinePricer (#285): editing a running
// promotion's discount leaves its line applied at the new price with the
// old pre-promotion snapshot, records one promotion_line.applied and no
// revert, and writes the SKU price -- one product-changed push -- once.
func TestUpdatePromotion_editOfRunningPromotionAppliesTheNewPriceInOneGo(t *testing.T) {
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()[:1]}
	current := int64(900) // the old 10% off 1000, live on the SKU
	skus := &stubSKUExistenceChecker{findResult: &pmsDomain.SKU{ID: "sku-1", PriceMinorUnits: 1000, SalePriceMinorUnits: &current}}
	salePrice := &stubSetPromotionSalePrice{}
	outbox := &eventrecordtest.Outbox{}
	pricer := apppromotions.NewLinePricer(skus, salePrice, lineRepo, outbox)
	uc := apppromotions.NewUpdatePromotionUseCase(newMockGormDBN(t, 2), runningPromotion(), lineRepo, skus, &stubSKUBatchLister{}, pricer, outbox)

	_, err := uc.Execute(context.Background(), updateInput(pctLine("sku-1")))

	require.NoError(t, err)
	assert.Equal(t, []string{"promotions.promotion_line.applied", "promotions.promotion.updated"}, outbox.Subjects())
	assert.Equal(t, 1, salePrice.applyCalls, "one SKU price write, so one channel push")
	assert.Equal(t, 0, salePrice.revertCalls)
	assert.Equal(t, int64(850), salePrice.gotSalePrice)
	require.Len(t, lineRepo.markedApplied, 1)
	assert.Equal(t, int64(899), *lineRepo.markedApplied[0].previousSalePriceMinorUnits, "the pre-promotion price, not the old discount")
	assert.Empty(t, lineRepo.markedReverted)
}

// An edit that leaves a running line's price as it is (e.g. only the name
// changed) re-marks the new line applied but writes no price at all.
func TestUpdatePromotion_unchangedRunningLinePushesNothing(t *testing.T) {
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()[:1]}
	current := int64(850)
	skus := &stubSKUExistenceChecker{findResult: &pmsDomain.SKU{ID: "sku-1", PriceMinorUnits: 1000, SalePriceMinorUnits: &current}}
	salePrice := &stubSetPromotionSalePrice{}
	outbox := &eventrecordtest.Outbox{}
	uc := apppromotions.NewUpdatePromotionUseCase(newMockGormDBN(t, 2), runningPromotion(), lineRepo, skus, &stubSKUBatchLister{}, apppromotions.NewLinePricer(skus, salePrice, lineRepo, outbox), outbox)

	_, err := uc.Execute(context.Background(), updateInput(pctLine("sku-1")))

	require.NoError(t, err)
	assert.Equal(t, 0, salePrice.applyCalls)
	require.Len(t, lineRepo.markedApplied, 1)
	assert.Equal(t, int64(899), *lineRepo.markedApplied[0].previousSalePriceMinorUnits)
}
