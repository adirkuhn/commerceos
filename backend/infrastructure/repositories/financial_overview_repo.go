package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/internal/txctx"
)

// FinancialOverviewRepo counts what the Today page's money part shows
// and no other use case reads as a number (application/finoverview); its
// financial years come from PeriodsRepo.
type FinancialOverviewRepo struct {
	*PeriodsRepo
	db *gorm.DB
}

func NewFinancialOverviewRepo(db *gorm.DB) *FinancialOverviewRepo {
	return &FinancialOverviewRepo{PeriodsRepo: NewPeriodsRepo(db), db: db}
}

func (r *FinancialOverviewRepo) count(ctx context.Context, op, query string) (int, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return 0, errors.New("financialOverviewRepo: operation called outside a transaction")
	}
	var n int64
	if err := tx.WithContext(ctx).Raw(query).Scan(&n).Error; err != nil {
		return 0, fmt.Errorf("financialOverviewRepo.%s: %w", op, err)
	}
	return int(n), nil
}

// DraftIncoming counts the purchase invoices, receipts and other incoming
// documents still to be booked.
func (r *FinancialOverviewRepo) DraftIncoming(ctx context.Context) (int, error) {
	return r.count(ctx, "DraftIncoming", `SELECT count(*) FROM incoming_documents WHERE status = 'draft'`)
}

// FixedAssets counts the fixed assets the shop keeps.
func (r *FinancialOverviewRepo) FixedAssets(ctx context.Context) (int, error) {
	return r.count(ctx, "FixedAssets", `SELECT count(*) FROM fixed_assets WHERE deleted_at IS NULL`)
}

// RulePaymentFailed counts the invoices an order rule issued but could not
// record their order's payment on (#121), still to record by hand.
func (r *FinancialOverviewRepo) RulePaymentFailed(ctx context.Context) (int, error) {
	return r.count(ctx, "RulePaymentFailed", `SELECT count(*) FROM invoices WHERE `+rulePaymentFailed)
}
