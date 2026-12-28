package inventory

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WatchProductStockUseCase tells staff when a product's stock crosses a
// line (#341): ran low (to its low stock threshold or below, still above
// 0) or ran out (0 or less). Run on each inventory.stock.changed for the
// SKU whose stock changed; the product's last standing is kept, so it is
// told once per crossing however many changes, events delivered twice or
// SKUs of one sync there are. A product never recorded (new since #341
// was released) is only recorded; archived products are never told.
type WatchProductStockUseCase struct {
	db        *gorm.DB
	stock     pmsDomain.ProductStockReader
	standings pmsDomain.StockStandingRepository
	outbox    eventrecord.Enqueuer
	// appURL is the admin's address, for the product's link.
	appURL string
}

func NewWatchProductStockUseCase(db *gorm.DB, stock pmsDomain.ProductStockReader, standings pmsDomain.StockStandingRepository, outbox eventrecord.Enqueuer, appURL string) *WatchProductStockUseCase {
	return &WatchProductStockUseCase{db: db, stock: stock, standings: standings, outbox: outbox, appURL: strings.TrimRight(appURL, "/")}
}

func (uc *WatchProductStockUseCase) Execute(ctx context.Context, skuID string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		s, err := uc.stock.StockOfSKU(ctx, skuID)
		if err != nil || s == nil || s.Archived {
			return err
		}
		now := pmsDomain.StandingOf(s.Total, s.Threshold)
		before, recorded, err := uc.standings.Swap(ctx, s.ProductID, now)
		if err != nil || !recorded {
			return err
		}
		var action events.ActionType
		switch pmsDomain.StockAlertOn(before, now) {
		case pmsDomain.AlertLow:
			action = events.ProductStockLowReached
		case pmsDomain.AlertOut:
			action = events.ProductStockOutReached
		default:
			return nil
		}
		return eventrecord.Record(ctx, uc.outbox, action, s.ProductID, eventrecord.Data{
			"product_name": s.Name, "sku": s.SKUCode, "image_url": s.ImageURL, "quantity": s.Total, "threshold": s.Threshold,
			"product_url": uc.appURL + "/products/" + s.ProductID,
		}, eventrecord.NewChanges().Set("stock_standing", string(before), string(now)))
	})
	if err != nil {
		return fmt.Errorf("watchProductStock: %w", err)
	}
	return nil
}
