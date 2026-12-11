package carriers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestOwnDeliveryClient(t *testing.T) {
	c := carriers.OwnDeliveryClient{}
	ctx := context.Background()

	assert.NoError(t, c.CancelShipment(ctx, "OWN1"), "voiding is local")
	_, err := c.CreateShipment(ctx, integrationsDomain.CreateCarrierShipmentRequest{})
	assert.ErrorIs(t, err, integrationsDomain.ErrCarrierOperationNotSupported, "labels are drawn by their own use case")
	_, err = c.GetLabel(ctx, "OWN1", "pdf", "a6")
	assert.ErrorIs(t, err, integrationsDomain.ErrCarrierOperationNotSupported, "the label is stored when made")
	_, err = c.GetTrackTrace(ctx, "OWN1")
	assert.ErrorIs(t, err, integrationsDomain.ErrCarrierOperationNotSupported)
	_, err = c.GetShipmentBarcode(ctx, "OWN1")
	assert.ErrorIs(t, err, integrationsDomain.ErrCarrierOperationNotSupported)
	_, err = c.GetDeliveryPriceEstimate(ctx, integrationsDomain.DeliveryPriceEstimateInput{})
	assert.ErrorIs(t, err, integrationsDomain.ErrCarrierOperationNotSupported)
}

func TestDefaultRegistry_buildsTheOwnDeliveryClient(t *testing.T) {
	client, err := carriers.NewDefaultRegistry().NewClient(integrationsDomain.CarrierCredentials{Provider: shippingDomain.ProviderInternal})
	require.NoError(t, err)
	assert.IsType(t, carriers.OwnDeliveryClient{}, client)
}

type storedConnections struct {
	integrationsDomain.ConnectionRepository
	asked []string
}

func (s *storedConnections) FindByID(_ context.Context, id string) (*integrationsDomain.Connection, error) {
	s.asked = append(s.asked, id)
	return &integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderPostNL}, nil
}

func TestWithOwnDeliveryConnection(t *testing.T) {
	const secret = "test-encryption-secret"
	stored := &storedConnections{}
	conns := carriers.WithOwnDeliveryConnection(stored, secret)
	ctx := tenant.WithTenantID(context.Background(), "11111111-1111-4111-8111-111111111111")

	own, err := conns.FindByID(ctx, shippingDomain.OwnDeliveryConnectionID)
	require.NoError(t, err)
	assert.Equal(t, shippingDomain.ProviderInternal, own.Provider)
	assert.Equal(t, "11111111-1111-4111-8111-111111111111", own.TenantID)
	plain, err := crypto.Decrypt(secret, own.ConsumerSecretEncrypted)
	require.NoError(t, err, "decrypts like any connection's secret")
	assert.Empty(t, plain)
	assert.Empty(t, stored.asked, "never looked up in the stored connections")

	other, err := conns.FindByID(ctx, "conn-1")
	require.NoError(t, err)
	assert.Equal(t, integrationsDomain.ProviderPostNL, other.Provider)
	assert.Equal(t, []string{"conn-1"}, stored.asked)
}
