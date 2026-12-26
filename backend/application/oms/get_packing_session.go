package oms

import (
	"context"
	"fmt"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// PackingSessionDetail mirrors PickingSessionDetail -- see that type's doc
// comment.
type PackingSessionDetail struct {
	Session   omsDomain.PackingSession
	LineItems []omsDomain.SalesOrderLineItem
	Scans     []omsDomain.PackScan
	// SKUs is the display of every SKU the scans put in the box, once each
	// -- a substitute's or extra item's SKU is on no order line, so the
	// screen has no other way to name it or show its photo.
	SKUs []pmsDomain.SKUDisplay
}

type GetPackingSessionUseCase struct {
	db           *gorm.DB
	sessionRepo  omsDomain.PackingSessionRepository
	lineItemRepo omsDomain.SalesOrderLineItemRepository
	scanRepo     omsDomain.PackScanRepository
	skuRepo      skuFinderForPickingImages
	variantRepo  variantFinderForPickingImages
	skuDisplays  pmsDomain.SKUDisplayLister
}

func NewGetPackingSessionUseCase(
	db *gorm.DB,
	sessionRepo omsDomain.PackingSessionRepository,
	lineItemRepo omsDomain.SalesOrderLineItemRepository,
	scanRepo omsDomain.PackScanRepository,
	skuRepo skuFinderForPickingImages,
	variantRepo variantFinderForPickingImages,
	skuDisplays pmsDomain.SKUDisplayLister,
) *GetPackingSessionUseCase {
	return &GetPackingSessionUseCase{
		db: db, sessionRepo: sessionRepo, lineItemRepo: lineItemRepo, scanRepo: scanRepo,
		skuRepo: skuRepo, variantRepo: variantRepo, skuDisplays: skuDisplays,
	}
}

func (uc *GetPackingSessionUseCase) Execute(ctx context.Context, id string) (*PackingSessionDetail, error) {
	var detail PackingSessionDetail
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		session, err := uc.sessionRepo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		detail.Session = *session

		lineItems, err := uc.lineItemRepo.ListBySalesOrder(ctx, session.SalesOrderID)
		if err != nil {
			return err
		}
		// attachProductIDsForPicking is generic over []SalesOrderLineItem --
		// reused as-is rather than duplicated (see that function's doc).
		if err := attachProductIDsForPicking(ctx, uc.skuRepo, uc.variantRepo, lineItems); err != nil {
			return err
		}
		detail.LineItems = omsDomain.StockedLines(lineItems)

		scans, err := uc.scanRepo.ListBySession(ctx, id)
		if err != nil {
			return err
		}
		detail.Scans = scans
		detail.SKUs, err = uc.scannedSKUs(ctx, scans)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getPackingSession: %w", err)
	}
	return &detail, nil
}

// scannedSKUs loads the display of each distinct scanned SKU in one call.
func (uc *GetPackingSessionUseCase) scannedSKUs(ctx context.Context, scans []omsDomain.PackScan) ([]pmsDomain.SKUDisplay, error) {
	seen := make(map[string]bool, len(scans))
	var ids []string
	for _, s := range scans {
		if s.SKUID != "" && !seen[s.SKUID] {
			seen[s.SKUID] = true
			ids = append(ids, s.SKUID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return uc.skuDisplays.ListDisplayByIDs(ctx, ids)
}
