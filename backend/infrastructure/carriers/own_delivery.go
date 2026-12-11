package carriers

import (
	"context"
	"fmt"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// OwnDeliveryClient is the carrier for orders the shop delivers itself.
// It has no outside API: the label is drawn and stored when it is made
// (CreateOwnDeliveryLabelUseCase) and served from there, cancelling just
// voids it, and there is no tracking or price.
type OwnDeliveryClient struct{}

var _ integrationsDomain.CarrierClient = OwnDeliveryClient{}

func (OwnDeliveryClient) CreateShipment(context.Context, integrationsDomain.CreateCarrierShipmentRequest) (integrationsDomain.CarrierShipmentResult, error) {
	return integrationsDomain.CarrierShipmentResult{}, integrationsDomain.ErrCarrierOperationNotSupported
}

// CancelShipment has nothing outside to delete: the shipment is voided
// where it is stored.
func (OwnDeliveryClient) CancelShipment(context.Context, string) error { return nil }

func (OwnDeliveryClient) GetLabel(context.Context, string, string, string) (integrationsDomain.LabelResult, error) {
	return integrationsDomain.LabelResult{}, integrationsDomain.ErrCarrierOperationNotSupported
}

func (OwnDeliveryClient) GetTrackTrace(context.Context, string) (integrationsDomain.TrackTraceResult, error) {
	return integrationsDomain.TrackTraceResult{}, integrationsDomain.ErrCarrierOperationNotSupported
}

func (OwnDeliveryClient) GetShipmentBarcode(context.Context, string) (string, error) {
	return "", integrationsDomain.ErrCarrierOperationNotSupported
}

func (OwnDeliveryClient) GetDeliveryPriceEstimate(context.Context, integrationsDomain.DeliveryPriceEstimateInput) ([]integrationsDomain.DeliveryPriceOption, error) {
	return nil, integrationsDomain.ErrCarrierOperationNotSupported
}

type ownDeliveryFactory struct{}

func (ownDeliveryFactory) NewClient(integrationsDomain.CarrierCredentials) (integrationsDomain.CarrierClient, error) {
	return OwnDeliveryClient{}, nil
}

// ownDeliveryConnections answers FindByID for the built-in own-delivery
// connection (shippingDomain.OwnDeliveryConnectionID), which has no stored
// row, and passes everything else to the stored connections -- so the
// shipping use cases treat own-delivery shipments like any other.
type ownDeliveryConnections struct {
	integrationsDomain.ConnectionRepository
	encSecret string
}

// WithOwnDeliveryConnection adds the built-in own-delivery connection to
// connections' FindByID. Listing is untouched: it is no connection a
// person manages.
func WithOwnDeliveryConnection(connections integrationsDomain.ConnectionRepository, encSecret string) integrationsDomain.ConnectionRepository {
	return ownDeliveryConnections{ConnectionRepository: connections, encSecret: encSecret}
}

func (c ownDeliveryConnections) FindByID(ctx context.Context, id string) (*integrationsDomain.Connection, error) {
	if id != shippingDomain.OwnDeliveryConnectionID {
		return c.ConnectionRepository.FindByID(ctx, id)
	}
	// The use cases decrypt every connection's secret; this one has none.
	secret, err := crypto.Encrypt(c.encSecret, "")
	if err != nil {
		return nil, fmt.Errorf("ownDeliveryConnection: %w", err)
	}
	return &integrationsDomain.Connection{
		ID: id, TenantID: tenant.IDFromContext(ctx), Provider: shippingDomain.ProviderInternal,
		Status: integrationsDomain.StatusConnected, ConsumerSecretEncrypted: secret,
	}, nil
}
