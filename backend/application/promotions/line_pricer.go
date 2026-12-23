package promotions

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
)

// setPromotionSalePrice narrows application/pms.SetPromotionSalePriceUseCase
// to its in-transaction methods (ISP): every line price change here runs in
// the caller's transaction, so the line row, its event and the SKU price
// commit together.
type setPromotionSalePrice interface {
	ApplyInTx(ctx context.Context, skuID string, salePriceMinorUnits int64) (previousSalePriceMinorUnits *int64, previousSaleEndDate *time.Time, err error)
	RevertInTx(ctx context.Context, skuID string, previousSalePriceMinorUnits *int64, previousSaleEndDate *time.Time) error
}

// LinePricer puts a PromotionSKU line's discount on its SKU's sale price or
// takes it off again, inside the transaction already in ctx (see
// tenant.WithTenant). Shared by the activation sweep's apply/revert use
// cases and by UpdatePromotionUseCase, which re-prices a running
// promotion's lines in the same transaction as the edit itself.
type LinePricer struct {
	skuLookup    skuPriceLookup
	setSalePrice setPromotionSalePrice
	lineRepo     promotionsDomain.PromotionSKURepository
	outbox       eventrecord.Enqueuer
}

func NewLinePricer(skuLookup skuPriceLookup, setSalePrice setPromotionSalePrice, lineRepo promotionsDomain.PromotionSKURepository, outbox eventrecord.Enqueuer) *LinePricer {
	return &LinePricer{skuLookup: skuLookup, setSalePrice: setSalePrice, lineRepo: lineRepo, outbox: outbox}
}

// ApplyInTx applies line, snapshotting the SKU's current sale price fields
// on it for a later revert.
func (p *LinePricer) ApplyInTx(ctx context.Context, line promotionsDomain.PromotionSKU) error {
	salePrice, err := p.salePriceFor(ctx, line)
	if err != nil {
		return err
	}
	previousPrice, previousEnd, err := p.setSalePrice.ApplyInTx(ctx, line.SKUID, salePrice)
	if err != nil {
		return err
	}
	return p.markApplied(ctx, line, salePrice, previousPrice, previousEnd)
}

// ReapplyInTx applies line in place of previous, an applied line for the
// same SKU that an edit replaces. The SKU's current sale price is
// previous's own discount, so previous's snapshot of the pre-promotion
// price is carried over instead -- the SKU never goes back to its old price
// in between. When the SKU already sells at the new price nothing is
// written, so an unchanged line pushes nothing to the channels.
func (p *LinePricer) ReapplyInTx(ctx context.Context, line, previous promotionsDomain.PromotionSKU) error {
	sku, err := p.skuLookup.FindByID(ctx, line.SKUID)
	if err != nil {
		return err
	}
	salePrice := computePromotionSalePrice(sku.PriceMinorUnits, line.DiscountType, line.DiscountValue)
	alreadyLive := sku.SalePriceMinorUnits != nil && *sku.SalePriceMinorUnits == salePrice && sku.SaleEndDate == nil
	if !alreadyLive {
		if _, _, err := p.setSalePrice.ApplyInTx(ctx, line.SKUID, salePrice); err != nil {
			return err
		}
	}
	return p.markApplied(ctx, line, salePrice, previous.PreviousSalePriceMinorUnits, previous.PreviousSaleEndDate)
}

// RevertInTx restores line's SKU to the sale price snapshotted when it was
// applied.
func (p *LinePricer) RevertInTx(ctx context.Context, line promotionsDomain.PromotionSKU) error {
	if err := p.setSalePrice.RevertInTx(ctx, line.SKUID, line.PreviousSalePriceMinorUnits, line.PreviousSaleEndDate); err != nil {
		return err
	}
	if err := p.lineRepo.MarkReverted(ctx, line.ID); err != nil {
		return err
	}
	return eventrecord.Record(ctx, p.outbox, events.PromotionLineReverted, line.ID, eventrecord.Data{
		"promotion_id": line.PromotionID, "sku_id": line.SKUID,
		"restored_sale_price_minor_units": line.PreviousSalePriceMinorUnits,
	})
}

func (p *LinePricer) salePriceFor(ctx context.Context, line promotionsDomain.PromotionSKU) (int64, error) {
	sku, err := p.skuLookup.FindByID(ctx, line.SKUID)
	if err != nil {
		return 0, fmt.Errorf("sku price: %w", err)
	}
	return computePromotionSalePrice(sku.PriceMinorUnits, line.DiscountType, line.DiscountValue), nil
}

func (p *LinePricer) markApplied(ctx context.Context, line promotionsDomain.PromotionSKU, salePrice int64, previousPrice *int64, previousEnd *time.Time) error {
	if err := p.lineRepo.MarkApplied(ctx, line.ID, previousPrice, previousEnd); err != nil {
		return err
	}
	return eventrecord.Record(ctx, p.outbox, events.PromotionLineApplied, line.ID, eventrecord.Data{
		"promotion_id": line.PromotionID, "sku_id": line.SKUID,
		"sale_price_minor_units": salePrice, "previous_sale_price_minor_units": previousPrice,
	})
}
