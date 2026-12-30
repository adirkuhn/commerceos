package channels

import (
	"context"
	"fmt"
	"strconv"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// FetchWooOrderByNumberInput names one shop order by the number its
// customer sees (#384), which an order-numbering plugin may make differ
// from the shop's own order id.
type FetchWooOrderByNumberInput struct {
	ConnectionID       string
	DefaultWarehouseID string
	Number             string
	// ExternalOrderID, when known, is the shop's own id of that order:
	// read directly, and taken only when its number is Number.
	ExternalOrderID string
}

// FetchWooOrderByNumberResult is ExecuteOne's result for the order found;
// NotFound when the shop has no order with exactly that number.
type FetchWooOrderByNumberResult struct {
	FetchWooOrderResult
	NotFound bool
}

// ExecuteByNumber finds the shop's order numbered in.Number and imports it
// exactly as ExecuteOne does. Only an order whose number is exactly
// in.Number is ever imported; none, or two, is NotFound.
func (uc *ImportWooOrdersUseCase) ExecuteByNumber(ctx context.Context, in FetchWooOrderByNumberInput) (*FetchWooOrderByNumberResult, error) {
	client, conn, err := uc.connect(ctx, in.ConnectionID)
	if err != nil {
		return nil, err
	}
	wo, err := findWooOrderByNumber(ctx, client, in.Number, in.ExternalOrderID)
	if err != nil {
		return nil, fmt.Errorf("importWooOrders.ExecuteByNumber: %w: %w", integrationsDomain.ErrWooRequestFailed, err)
	}
	if wo == nil {
		return &FetchWooOrderByNumberResult{NotFound: true}, nil
	}
	return &FetchWooOrderByNumberResult{FetchWooOrderResult: *uc.importFetched(ctx, conn, client, in.DefaultWarehouseID, *wo)}, nil
}

// findWooOrderByNumber is the shop's order numbered number; nil when it
// has none with exactly that number. With externalID it reads only that
// order; else a number that is a whole number is first tried as the id
// (a shop without a numbering plugin), then the shop is searched.
func findWooOrderByNumber(ctx context.Context, client integrationsDomain.WooClient, number, externalID string) (*integrationsDomain.WooOrder, error) {
	if externalID != "" {
		wo, err := client.GetOrder(ctx, externalID)
		if err != nil {
			return nil, err
		}
		return numbered(wo, number), nil
	}
	if _, err := strconv.Atoi(number); err == nil {
		// An error here (an id no order has, among others) is not the
		// answer: the search below still looks by number.
		if wo, err := client.GetOrder(ctx, number); err == nil && numbered(wo, number) != nil {
			return wo, nil
		}
	}
	found, err := client.SearchOrders(ctx, number)
	if err != nil {
		return nil, err
	}
	var match *integrationsDomain.WooOrder
	for i := range found {
		if found[i].Number != number {
			continue
		}
		if match != nil {
			return nil, nil // two orders show that number: neither is sure
		}
		match = &found[i]
	}
	return match, nil
}

// numbered is wo when its number is number, else nil.
func numbered(wo *integrationsDomain.WooOrder, number string) *integrationsDomain.WooOrder {
	if wo == nil || wo.Number != number {
		return nil
	}
	return wo
}
