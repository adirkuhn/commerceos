package pms

import "context"

// StockStanding is where a product's total stock is against its lines
// (#341): above its low stock threshold, at or below it, or at 0 or less.
// The same lines as the Low/Out filter (StockLevel).
type StockStanding string

const (
	StockNormal StockStanding = "normal"
	StockLow    StockStanding = "low"
	StockOut    StockStanding = "out"
)

// StandingOf is a total's standing for a threshold; a threshold of 0
// means the product is never low.
func StandingOf(total, threshold int64) StockStanding {
	switch {
	case total <= 0:
		return StockOut
	case threshold > 0 && total <= threshold:
		return StockLow
	}
	return StockNormal
}

// StockAlert is what staff are told when a product's standing changes.
type StockAlert string

const (
	AlertNone StockAlert = ""
	AlertLow  StockAlert = "low"
	AlertOut  StockAlert = "out"
)

// StockAlertOn is the alert for a standing going from before to now: one
// as stock crosses a line down, none while it stays below it, and again
// only once it went back above. A drop straight to 0 is "out" only, and
// out to low (restocked, still under the low line) is nothing.
func StockAlertOn(before, now StockStanding) StockAlert {
	switch {
	case now == StockOut && before != StockOut:
		return AlertOut
	case now == StockLow && before == StockNormal:
		return AlertLow
	}
	return AlertNone
}

// StockStandingRepository keeps each product's last standing, so an
// alert goes once per crossing however often its stock changes.
type StockStandingRepository interface {
	// Swap records now as the product's standing and gives the one before,
	// the row locked till the transaction ends; recorded is false when
	// the product had none (then nothing was there to compare).
	Swap(ctx context.Context, productID string, now StockStanding) (before StockStanding, recorded bool, err error)
}

// ProductStock is a product's total stock and low line, read for the SKU
// whose stock changed (#341): SKUCode and ImageURL are that SKU's (its
// variant's picture, else the product's first).
type ProductStock struct {
	ProductID string
	Name      string
	SKUCode   string
	ImageURL  string
	Archived  bool
	Total     int64
	Threshold int64
}

// ProductStockReader reads a SKU's product stock.
type ProductStockReader interface {
	// StockOfSKU is nil when the SKU (or its product) is gone.
	StockOfSKU(ctx context.Context, skuID string) (*ProductStock, error)
}
