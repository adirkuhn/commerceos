package repositories

import (
	"context"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"gorm.io/gorm"
)

// CountSQLForTest is the statement Count runs for filter, its values
// written in, for the planner-cost test of the queue filters.
func (r *SalesOrderRepo) CountSQLForTest(ctx context.Context, filter omsDomain.ListSalesOrdersFilter) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	return tx.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var n int64
		return salesOrdersMatching(ctx, tx, filter).Count(&n)
	}), nil
}
