package customers

import (
	"context"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
)

type missingOrderImport interface {
	Import(ctx context.Context, ref appchannels.MissingOrderRef) bool
}

// MissingOrders lets the contact API fetch, from the shop, an order not
// imported yet (#384), through the channels' on-demand order import.
type MissingOrders struct{ Import missingOrderImport }

func (m MissingOrders) FetchOrder(ctx context.Context, number, externalOrderID string) bool {
	return m.Import.Import(ctx, appchannels.MissingOrderRef{Number: number, ExternalOrderID: externalOrderID})
}
