package deliveries_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const routingSecret = "0123456789abcdef0123456789abcdef"

type fakeRoutingKeys struct {
	encrypted string
	setAt     time.Time
	deleted   bool
}

func (f *fakeRoutingKeys) Get(context.Context) (string, error) { return f.encrypted, nil }
func (f *fakeRoutingKeys) Set(_ context.Context, e string, at time.Time) error {
	f.encrypted, f.setAt = e, at
	return nil
}
func (f *fakeRoutingKeys) Delete(context.Context) error {
	f.encrypted, f.deleted = "", true
	return nil
}

type fakeShop struct{ addr *deliveries.ShopAddress }

func (f fakeShop) ShopAddress(context.Context) (*deliveries.ShopAddress, error) { return f.addr, nil }

func shopAt() fakeShop {
	return fakeShop{addr: &deliveries.ShopAddress{
		Place: deliveriesDomain.Place{Country: "NL", Postcode: "1000 AA", Address1: "Kerkstraat 2"},
		Label: "Kerkstraat 2, 1000 AA Amsterdam, NL",
	}}
}

func TestRouting_SavesTheKeyEncryptedForAnAdmin(t *testing.T) {
	keys := &fakeRoutingKeys{}
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewRoutingUseCase(newMockGormDB(t, 2), keys, shopAt(), outbox, routingSecret, clock)

	require.NoError(t, uc.SetKey(ctxAs(tenant.RoleCustomerAdmin), "  ors-key  "))

	assert.NotContains(t, keys.encrypted, "ors-key", "never stored in plain text")
	plain, err := crypto.Decrypt(routingSecret, keys.encrypted)
	require.NoError(t, err)
	assert.Equal(t, "ors-key", plain)
	assert.Equal(t, fixedNow, keys.setAt)
	assert.Equal(t, []string{"deliveries.routing.connected"}, outbox.Subjects())

	status, err := uc.Status(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.True(t, status.Connected)
	assert.Equal(t, "Kerkstraat 2, 1000 AA Amsterdam, NL", status.Start.Label)
}

func TestRouting_OnlyAnOwnerOrAdminChangesTheKey(t *testing.T) {
	keys := &fakeRoutingKeys{}
	uc := deliveries.NewRoutingUseCase(newMockGormDB(t, 0), keys, shopAt(), &eventrecordtest.Outbox{}, routingSecret, clock)

	assert.ErrorIs(t, uc.SetKey(ctxAs(tenant.RoleCustomerUser), "k"), deliveriesDomain.ErrSettingsForbidden)
	assert.ErrorIs(t, uc.RemoveKey(ctxAs(tenant.RoleCustomerUser)), deliveriesDomain.ErrSettingsForbidden)
	assert.ErrorIs(t, uc.SetKey(ctxAs(tenant.RoleCustomerOwner), " "), deliveriesDomain.ErrRoutingKeyRequired)
	assert.Empty(t, keys.encrypted)
}

func TestRouting_RemovesTheKey(t *testing.T) {
	keys := &fakeRoutingKeys{encrypted: "x"}
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewRoutingUseCase(newMockGormDB(t, 2), keys, fakeShop{}, outbox, routingSecret, clock)

	require.NoError(t, uc.RemoveKey(ctxAs(tenant.RoleCustomerOwner)))

	assert.True(t, keys.deleted)
	assert.Equal(t, []string{"deliveries.routing.disconnected"}, outbox.Subjects())
	status, err := uc.Status(ctxAs(tenant.RoleCustomerUser))
	require.NoError(t, err)
	assert.False(t, status.Connected)
	assert.Nil(t, status.Start, "no sender address set")
}
