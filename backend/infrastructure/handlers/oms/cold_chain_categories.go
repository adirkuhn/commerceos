package oms

import (
	"context"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

type deliverySettingsReader interface {
	Execute(ctx context.Context) (*deliveriesDomain.Settings, error)
}

// coldChainFromDeliveries gives the picking/packing queues the categories
// marked cold chain in the Deliveries settings (through its use case, not
// its repository).
type coldChainFromDeliveries struct{ settings deliverySettingsReader }

func (c coldChainFromDeliveries) ColdChainCategoryIDs(ctx context.Context) ([]string, error) {
	s, err := c.settings.Execute(ctx)
	if err != nil || s == nil {
		return nil, err
	}
	return s.ColdChainCategoryIDs, nil
}
