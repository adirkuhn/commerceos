package promotions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"

	"github.com/stretchr/testify/require"

	apppromotions "github.com/adirkuhn/commerceos/application/promotions"
	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
)

// orderedReverter records, per revert, whether the promotion's lines or the
// promotion itself had already been removed -- the revert must come first,
// or the pre-promotion price snapshot on the line is lost for good.
type orderedReverter struct {
	lineRepo  *stubPromotionSKURepo
	promoRepo *stubPromotionRepo
	reverted  []string
	removedBy []bool
	err       error
}

func (r *orderedReverter) Execute(_ context.Context, line promotionsDomain.PromotionSKU) error {
	r.reverted = append(r.reverted, line.ID)
	r.removedBy = append(r.removedBy, len(r.lineRepo.deletedByPromotion) > 0 || len(r.promoRepo.deleted) > 0)
	return r.err
}

func TestDeletePromotion_restoresLivePricesBeforeDeleting(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1"}}
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
	reverter := &orderedReverter{lineRepo: lineRepo, promoRepo: promoRepo}
	uc := apppromotions.NewDeletePromotionUseCase(newMockGormDBN(t, 2), promoRepo, lineRepo, reverter, &eventrecordtest.Outbox{})

	err := uc.Execute(context.Background(), "promo-1")

	require.NoError(t, err)
	require.Equal(t, []string{"live"}, reverter.reverted)
	require.Equal(t, []bool{false}, reverter.removedBy)
	require.Equal(t, []string{"promo-1"}, promoRepo.deleted)
}

func TestDeletePromotion_revertFailureKeepsPromotion(t *testing.T) {
	promoRepo := &stubPromotionRepo{findResult: &promotionsDomain.Promotion{ID: "promo-1"}}
	lineRepo := &stubPromotionSKURepo{listResult: liveAndIdleLines()}
	boom := errors.New("price update failed")
	uc := apppromotions.NewDeletePromotionUseCase(newMockGormDBN(t, 2), promoRepo, lineRepo, &orderedReverter{lineRepo: lineRepo, promoRepo: promoRepo, err: boom}, &eventrecordtest.Outbox{})

	err := uc.Execute(context.Background(), "promo-1")

	require.ErrorIs(t, err, boom)
	require.Empty(t, promoRepo.deleted)
}
