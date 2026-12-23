package promotions

import (
	"context"
	"fmt"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"strings"
	"time"

	promotionsDomain "github.com/adirkuhn/commerceos/domain/promotions"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type UpdatePromotionInput struct {
	ID       string
	Name     string
	Type     promotionsDomain.PromotionType
	StartsAt time.Time
	EndsAt   *time.Time
	Status   promotionsDomain.PromotionStatus
	Lines    []PromotionLineInput
}

// linePricing narrows LinePricer to what an edit needs (ISP): every price
// change runs in the edit's own transaction.
type linePricing interface {
	ReapplyInTx(ctx context.Context, line, previous promotionsDomain.PromotionSKU) error
	RevertInTx(ctx context.Context, line promotionsDomain.PromotionSKU) error
}

type UpdatePromotionUseCase struct {
	db         *gorm.DB
	promoRepo  promotionsDomain.PromotionRepository
	lineRepo   promotionsDomain.PromotionSKURepository
	skuChecker skuExistenceChecker
	batches    skuBatchLister
	pricer     linePricing
	outbox     eventrecord.Enqueuer
}

func NewUpdatePromotionUseCase(db *gorm.DB, promoRepo promotionsDomain.PromotionRepository, lineRepo promotionsDomain.PromotionSKURepository, skuChecker skuExistenceChecker, batches skuBatchLister, pricer linePricing, outbox eventrecord.Enqueuer) *UpdatePromotionUseCase {
	return &UpdatePromotionUseCase{db: db, promoRepo: promoRepo, lineRepo: lineRepo, skuChecker: skuChecker, batches: batches, pricer: pricer, outbox: outbox}
}

// Execute replaces the promotion's whole line set wholesale (delete then
// recreate) rather than diffing individual lines -- simplest correct
// approach for a small per-promotion line count; same tradeoff UpdateSKU's
// sibling domains accept elsewhere for small child collections.
//
// Validation runs first (read-only, plus the clearance batch check, which
// must run outside a transaction). Everything else -- the promotion, its
// new lines and every SKU price change -- commits in one transaction, so a
// channel never sees an interim price (#285): a line live on its SKU whose
// SKU stays in a still-running promotion is re-applied at its new discount
// straight away, carrying over its pre-promotion price snapshot; a live
// line removed by the edit, or whose promotion no longer runs, is
// reverted. Lines for SKUs that were not live stay un-applied for the
// promotion_activation sweep, which snapshots the SKU's price itself.
func (uc *UpdatePromotionUseCase) Execute(ctx context.Context, in UpdatePromotionInput) (*promotionsDomain.Promotion, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("updatePromotion: %w", promotionsDomain.ErrPromotionNameRequired)
	}
	if err := validatePromotionType(in.Type); err != nil {
		return nil, fmt.Errorf("updatePromotion: %w", err)
	}
	if in.EndsAt != nil && !in.EndsAt.After(in.StartsAt) {
		return nil, fmt.Errorf("updatePromotion: %w", promotionsDomain.ErrPromotionEndBeforeStart)
	}
	if err := validatePromotionStatus(in.Status); err != nil {
		return nil, fmt.Errorf("updatePromotion: %w", err)
	}

	var existingLines []promotionsDomain.PromotionSKU
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if _, err := uc.promoRepo.FindByID(ctx, in.ID); err != nil {
			return err
		}
		if _, err := validateLines(ctx, uc.skuChecker, in.Lines); err != nil {
			return err
		}
		var err error
		existingLines, err = uc.lineRepo.ListByPromotion(ctx, in.ID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("updatePromotion: %w", err)
	}
	if err := validateClearanceBatches(ctx, uc.batches, in.Lines, clearanceBatchIDs(existingLines)); err != nil {
		return nil, fmt.Errorf("updatePromotion: %w", err)
	}

	var promo promotionsDomain.Promotion
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.promoRepo.FindByID(ctx, in.ID)
		if err != nil {
			return err
		}
		// Re-read under the write: the sweep may have applied or reverted a
		// line since validation, and the snapshot must be the current one.
		oldLines, err := uc.lineRepo.ListByPromotion(ctx, in.ID)
		if err != nil {
			return err
		}

		before := *existing
		existing.Name = name
		existing.Type = in.Type
		existing.StartsAt = in.StartsAt
		existing.EndsAt = in.EndsAt
		existing.Status = in.Status
		existing.UpdatedAt = time.Now()
		if err := uc.promoRepo.Update(ctx, existing); err != nil {
			return err
		}
		promo = *existing

		carried, err := uc.revertDroppedLines(ctx, oldLines, in.Lines, promo.IsLiveAt(time.Now()))
		if err != nil {
			return err
		}
		created, err := uc.replaceLines(ctx, promo.ID, in.Lines, carried)
		if err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.PromotionUpdated, promo.ID, promotionChanges(before, promo, oldLines, created))
	})
	if err != nil {
		return nil, fmt.Errorf("updatePromotion: %w", err)
	}
	return &promo, nil
}

// revertDroppedLines reverts every line live on its SKU that the edit does
// not carry over, and returns the ones it does, by SKU: a live line is
// carried over while the promotion still runs and its SKU is still in it.
// Runs before the old lines are deleted -- the pre-promotion price snapshot
// lives only on them.
func (uc *UpdatePromotionUseCase) revertDroppedLines(ctx context.Context, oldLines []promotionsDomain.PromotionSKU, newLines []PromotionLineInput, live bool) (map[string]promotionsDomain.PromotionSKU, error) {
	kept := make(map[string]bool, len(newLines))
	for _, l := range newLines {
		kept[l.SKUID] = true
	}
	carried := map[string]promotionsDomain.PromotionSKU{}
	for _, old := range oldLines {
		if !old.Applied {
			continue
		}
		if live && kept[old.SKUID] && old.FinishedAt == nil {
			carried[old.SKUID] = old
			continue
		}
		if err := uc.pricer.RevertInTx(ctx, old); err != nil {
			return nil, err
		}
	}
	return carried, nil
}

// replaceLines swaps the promotion's lines for newLines, re-applying each
// one whose SKU had a live line carried over.
func (uc *UpdatePromotionUseCase) replaceLines(ctx context.Context, promotionID string, newLines []PromotionLineInput, carried map[string]promotionsDomain.PromotionSKU) ([]promotionsDomain.PromotionSKU, error) {
	if err := uc.lineRepo.DeleteByPromotion(ctx, promotionID); err != nil {
		return nil, err
	}
	now := time.Now()
	created := make([]promotionsDomain.PromotionSKU, 0, len(newLines))
	for _, l := range newLines {
		line := promotionsDomain.PromotionSKU{
			TenantID: tenant.IDFromContext(ctx), PromotionID: promotionID, SKUID: l.SKUID, BatchID: l.BatchID,
			DiscountType: l.DiscountType, DiscountValue: l.DiscountValue, CreatedAt: now,
		}
		if err := uc.lineRepo.Create(ctx, &line); err != nil {
			return nil, err
		}
		if previous, ok := carried[l.SKUID]; ok {
			if err := uc.pricer.ReapplyInTx(ctx, line, previous); err != nil {
				return nil, err
			}
		}
		created = append(created, line)
	}
	return created, nil
}
