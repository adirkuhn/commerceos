package deliveries

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type stubSender struct{ sender *integrationsDomain.CarrierAddress }

func (s stubSender) Resolve(context.Context) (appshipping.ShipmentAddresses, error) {
	return appshipping.ShipmentAddresses{Sender: s.sender}, nil
}

func TestShopAddress_IsTheSenderAddress(t *testing.T) {
	got, err := shopAddress{resolver: stubSender{sender: &integrationsDomain.CarrierAddress{
		Company: "Shop", Street: "Kerkstraat", Number: "2", NumberSuffix: "A", PostalCode: "1000 AA", City: "Amsterdam", CC: "NL",
	}}}.ShopAddress(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "Kerkstraat 2A, 1000 AA Amsterdam, NL", got.Label)
	assert.Equal(t, "1000 AA", got.Place.Postcode)
	assert.Equal(t, "NL|1000AA|2", got.Place.Key())
}

func TestShopAddress_NoneSet(t *testing.T) {
	for _, sender := range []*integrationsDomain.CarrierAddress{nil, {Street: "Kerkstraat"}} {
		got, err := shopAddress{resolver: stubSender{sender: sender}}.ShopAddress(context.Background())
		require.NoError(t, err)
		assert.Nil(t, got)
	}
}
