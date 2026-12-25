package repositories

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// SettledStateForTest is an invoice's balance and state as the store works
// them out, for the parity test with invoices.Settlement.
type SettledStateForTest = settledState

// SettledStatesForTest is settledStates.
func (r *InvoiceRepo) SettledStatesForTest(ctx context.Context, f invoices.Filter, today time.Time) ([]SettledStateForTest, error) {
	return r.settledStates(ctx, f, today)
}
