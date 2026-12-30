package customers

import (
	"context"
	"fmt"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type salesOrdersByNumber interface {
	FindByNumber(ctx context.Context, number string) (*omsDomain.SalesOrder, error)
}

// OrderCustomers tells the contact API who an order belongs to (#374), by
// the order's number; the caller's transaction is in ctx.
type OrderCustomers struct{ Orders salesOrdersByNumber }

// OwnerOfOrder is the order numbered number and its customer ("" for a
// guest order); nil when there is no such order.
func (o OrderCustomers) OwnerOfOrder(ctx context.Context, number string) (*appcustomers.OrderOwner, error) {
	order, err := o.Orders.FindByNumber(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("orderCustomers: %w", err)
	}
	if order == nil {
		return nil, nil
	}
	owner := &appcustomers.OrderOwner{OrderID: order.ID}
	if order.CustomerID != nil {
		owner.CustomerID = *order.CustomerID
	}
	return owner, nil
}
