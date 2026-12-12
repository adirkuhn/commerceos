package deliveries

import (
	"context"
	"strings"

	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type senderResolver interface {
	Resolve(ctx context.Context) (appshipping.ShipmentAddresses, error)
}

// shopAddress is where delivery routes start: the shop's sender address,
// the same one the own delivery label prints.
type shopAddress struct{ resolver senderResolver }

func (s shopAddress) ShopAddress(ctx context.Context) (*appdeliveries.ShopAddress, error) {
	addrs, err := s.resolver.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	return toShopAddress(addrs.Sender), nil
}

func toShopAddress(a *integrationsDomain.CarrierAddress) *appdeliveries.ShopAddress {
	if a == nil || strings.TrimSpace(a.PostalCode) == "" {
		return nil
	}
	street := strings.TrimSpace(strings.Join([]string{a.Street, a.Number + a.NumberSuffix}, " "))
	var parts []string
	for _, p := range []string{street, strings.TrimSpace(a.PostalCode + " " + a.City), a.CC} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return &appdeliveries.ShopAddress{
		Place: deliveriesDomain.Place{Country: a.CC, Postcode: a.PostalCode, Address1: street},
		Label: strings.Join(parts, ", "),
	}
}
