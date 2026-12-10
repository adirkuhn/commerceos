package oms

import (
	"context"
	"fmt"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// ListSalesOrderChargeTotalsUseCase reads what a page of orders charges
// for shipping and fees -- their charge lines added up, in one read for
// the page.
type ListSalesOrderChargeTotalsUseCase struct {
	db    *gorm.DB
	lines omsDomain.SalesOrderLineItemRepository
}

func NewListSalesOrderChargeTotalsUseCase(db *gorm.DB, lines omsDomain.SalesOrderLineItemRepository) *ListSalesOrderChargeTotalsUseCase {
	return &ListSalesOrderChargeTotalsUseCase{db: db, lines: lines}
}

// Execute maps each order with charges to their totals; an order without
// any is not in the map.
func (uc *ListSalesOrderChargeTotalsUseCase) Execute(ctx context.Context, salesOrderIDs []string) (map[string]omsDomain.ChargeTotals, error) {
	out := map[string]omsDomain.ChargeTotals{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.lines.ChargeTotalsBySalesOrders(ctx, salesOrderIDs)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listSalesOrderChargeTotals: %w", err)
	}
	return out, nil
}
