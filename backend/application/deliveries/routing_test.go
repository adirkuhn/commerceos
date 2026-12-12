package deliveries_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const routingSecret = "0123456789abcdef0123456789abcdef"

// fakeRoutingKeys is the connected planner key, encrypted; "" for none.
type fakeRoutingKeys struct{ encrypted string }

func (f *fakeRoutingKeys) Get(context.Context) (string, error) { return f.encrypted, nil }

type fakeShop struct{ addr *deliveries.ShopAddress }

func (f fakeShop) ShopAddress(context.Context) (*deliveries.ShopAddress, error) { return f.addr, nil }

func shopAt() fakeShop {
	return fakeShop{addr: &deliveries.ShopAddress{
		Place: deliveriesDomain.Place{Country: "NL", Postcode: "1000 AA", Address1: "Kerkstraat 2"},
		Label: "Kerkstraat 2, 1000 AA Amsterdam, NL",
	}}
}

func TestRouting_ConnectedWhenAPlannerKeyIsConnected(t *testing.T) {
	uc := deliveries.NewRoutingUseCase(newMockGormDB(t, 1), &fakeRoutingKeys{encrypted: "enc"}, shopAt())

	status, err := uc.Status(ctxAs(tenant.RoleCustomerUser))

	require.NoError(t, err)
	assert.True(t, status.Connected)
	assert.Equal(t, "Kerkstraat 2, 1000 AA Amsterdam, NL", status.Start.Label)
}

func TestRouting_NotConnectedWithoutAKey(t *testing.T) {
	uc := deliveries.NewRoutingUseCase(newMockGormDB(t, 1), &fakeRoutingKeys{}, fakeShop{})

	status, err := uc.Status(ctxAs(tenant.RoleCustomerUser))

	require.NoError(t, err)
	assert.False(t, status.Connected)
	assert.Nil(t, status.Start, "no sender address set")
}
