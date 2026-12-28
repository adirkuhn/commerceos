package oms

import (
	"context"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// addedItemPricer prices an item added with a price as its order line is
// (AddSalesOrderLineItemUseCase.AmountInclTax), in the caller's
// transaction.
type addedItemPricer interface {
	AmountInclTax(ctx context.Context, skuID string, quantity, unitPriceMinorUnits int64) (int64, error)
}

// addedAmounts prices every item added with a price among changes, by
// change id (#335). A nil pricer prices them at unit price × quantity.
func addedAmounts(ctx context.Context, p addedItemPricer, changes []omsDomain.StagedChange) (omsDomain.AddedAmount, error) {
	if p == nil {
		return omsDomain.UnitPriceTimesQuantity, nil
	}
	by := map[string]int64{}
	for _, c := range changes {
		if c.Action != omsDomain.ChangeNewItem || c.PriceMinorUnits == nil || *c.PriceMinorUnits == 0 {
			continue
		}
		amount, err := p.AmountInclTax(ctx, c.SKUID, c.Quantity, *c.PriceMinorUnits)
		if err != nil {
			return nil, err
		}
		by[c.ID] = amount
	}
	return func(c omsDomain.StagedChange) int64 { return by[c.ID] }, nil
}

// refundsAndAddedItems: the session both refunds an item and adds one
// with a price, so the refund needs settling (only then are the added
// items priced, which reads the database).
func refundsAndAddedItems(changes []omsDomain.StagedChange) bool {
	var refund, added bool
	for _, c := range changes {
		refund = refund || c.Action == omsDomain.ChangeRefund
		added = added || (c.Action == omsDomain.ChangeNewItem && c.PriceMinorUnits != nil && *c.PriceMinorUnits != 0)
	}
	return refund && added
}
