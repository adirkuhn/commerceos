package deliveries

import "context"

// AssignToCourier gives orders to a courier for a warehouse handover (see
// application/shipping.HandoverCourierAssigner). Orders Assign skips (paid
// out, gone) stay as they are: the handover still happened.
func (uc *AssignmentsUseCase) AssignToCourier(ctx context.Context, salesOrderIDs []string, courierID string) error {
	_, err := uc.Assign(ctx, AssignInput{SalesOrderIDs: salesOrderIDs, CourierID: courierID})
	return err
}
