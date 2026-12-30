package customers

import (
	"context"
	"fmt"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type salesOrdersByNumber interface {
	FindByNumber(ctx context.Context, number string) (*omsDomain.SalesOrder, error)
}

// OrderCustomers tells the contact API who an order belongs to (#374), by
// the order's number; the caller's transaction is in ctx.
type OrderCustomers struct{ Orders salesOrdersByNumber }

// CustomerOfOrder is the id of the customer of the order numbered number;
// empty for a guest order or no such order, found false for the latter.
func (o OrderCustomers) CustomerOfOrder(ctx context.Context, number string) (string, bool, error) {
	order, err := o.Orders.FindByNumber(ctx, number)
	if err != nil {
		return "", false, fmt.Errorf("orderCustomers: %w", err)
	}
	if order == nil {
		return "", false, nil
	}
	if order.CustomerID == nil {
		return "", true, nil
	}
	return *order.CustomerID, true, nil
}
