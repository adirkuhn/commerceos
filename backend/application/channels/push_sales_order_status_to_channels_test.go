package channels_test

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

func newPushSalesOrderStatusUseCase(t *testing.T, n int, salesOrderRepo *stubOrdersSalesOrderRepo, connRepo *stubConnectionRepo, wooFactory *stubWooClientFactory) *appchannels.PushSalesOrderStatusToChannelsUseCase {
	t.Helper()
	return newPushSalesOrderStatusUseCaseWithShipments(t, n, salesOrderRepo, &stubShipmentRepo{}, connRepo, wooFactory)
}

func newPushSalesOrderStatusUseCaseWithShipments(t *testing.T, n int, salesOrderRepo *stubOrdersSalesOrderRepo, shipmentRepo *stubShipmentRepo, connRepo *stubConnectionRepo, wooFactory *stubWooClientFactory) *appchannels.PushSalesOrderStatusToChannelsUseCase {
	t.Helper()
	return newPushSalesOrderStatusUseCaseWithOverrides(t, n, salesOrderRepo, shipmentRepo, &stubCarrierOverrideRepo{}, connRepo, wooFactory)
}

func newPushSalesOrderStatusUseCaseWithOverrides(t *testing.T, n int, salesOrderRepo *stubOrdersSalesOrderRepo, shipmentRepo *stubShipmentRepo, overrideRepo *stubCarrierOverrideRepo, connRepo *stubConnectionRepo, wooFactory *stubWooClientFactory) *appchannels.PushSalesOrderStatusToChannelsUseCase {
	t.Helper()
	return appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, n), salesOrderRepo, shipmentRepo, overrideRepo, connRepo,
		wooOrigins(map[string]string{"so-1": "501"}), wooFactory, testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})
}

func TestPushSalesOrderStatusToChannels_wooOrder_pushesMappedStatus(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusOnHold,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCase(t, 3, salesOrderRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	require.Len(t, wooClient.updateOrderStatusCalls, 1)
	assert.Equal(t, "501", wooClient.updateOrderStatusCalls[0].externalOrderID)
	assert.Equal(t, "on-hold", wooClient.updateOrderStatusCalls[0].status)
}

func TestPushSalesOrderStatusToChannels_shippedWooOrder_pushesOnHoldAndAttachesShipmentNote(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusShipped,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{ID: "ship-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1", TrackingURL: "https://postnl.nl/tracktrace/?B=3SMYPA1"}},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCaseWithShipments(t, 5, salesOrderRepo, shipmentRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	require.Len(t, wooClient.updateOrderStatusCalls, 1)
	assert.Equal(t, "on-hold", wooClient.updateOrderStatusCalls[0].status, "Woo has no native shipped status -- CommerceOS's own record still says Shipped")
	require.Len(t, wooClient.addOrderNoteCalls, 1)
	assert.Equal(t, "501", wooClient.addOrderNoteCalls[0].externalOrderID)
	assert.Equal(t, "Shipped via PostNL, tracking 3SMYPA1 - https://postnl.nl/tracktrace/?B=3SMYPA1", wooClient.addOrderNoteCalls[0].note)
}

func TestPushSalesOrderStatusToChannels_shippedWooOrder_configuredTemplateWinsOverMyParcelLink(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusShipped,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{
			ID: "ship-1", ConnectionID: connID, Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1",
			RecipientPostalCode: "1251 SB", TrackingURL: "https://myparcel-default/x",
		}},
	}}
	tmpl := "https://postnl.nl/tracktrace/?B={barcode}&P={postcode}&D=NL&T=C&L=EN"
	overrideRepo := &stubCarrierOverrideRepo{byConnectionAndCarrier: map[string]shippingDomain.ShippingCarrierOverride{
		connID + "|" + shippingDomain.CarrierPostNL.String(): {TrackingURLTemplate: &tmpl},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCaseWithOverrides(t, 5, salesOrderRepo, shipmentRepo, overrideRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	require.Len(t, wooClient.addOrderNoteCalls, 1)
	assert.Equal(t, "Shipped via PostNL, tracking 3SMYPA1 - https://postnl.nl/tracktrace/?B=3SMYPA1&P=1251%20SB&D=NL&T=C&L=EN", wooClient.addOrderNoteCalls[0].note)
}

func TestPushSalesOrderStatusToChannels_shippedWooOrder_noTrackingURLYet_noteOmitsLink(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusShipped,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{ID: "ship-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1"}},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCaseWithShipments(t, 5, salesOrderRepo, shipmentRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	require.Len(t, wooClient.addOrderNoteCalls, 1)
	assert.Equal(t, "Shipped via PostNL, tracking 3SMYPA1", wooClient.addOrderNoteCalls[0].note, "no tracking URL yet -- note falls back to barcode only")
}

func TestPushSalesOrderStatusToChannels_onHoldForUnrelatedReason_doesNotAttachNote(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusOnHold,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{ID: "ship-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1"}},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCaseWithShipments(t, 3, salesOrderRepo, shipmentRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	assert.Empty(t, wooClient.addOrderNoteCalls, "on-hold set for a reason other than fulfillment (e.g. a manual/payment-review hold) must not get a shipment note")
}

func TestPushSalesOrderStatusToChannels_noteFailure_doesNotFailThePush(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusShipped,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{ID: "ship-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1"}},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{addOrderNoteErr: errors.New("woo unreachable")}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCaseWithShipments(t, 5, salesOrderRepo, shipmentRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.NoError(t, err, "the status update already succeeded -- a note failure is best-effort, logged not returned")
}

func TestPushSalesOrderStatusToChannels_nonWooSource_isNoOp(t *testing.T) {
	order := &omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusCompleted}
	origins := &stubOriginReader{byOrder: map[string]integrationsDomain.SalesOrderOrigin{
		"so-1": {SalesOrderID: "so-1", Origin: integrationsDomain.OriginPOS, ExternalOrderID: "pos-1"},
	}}
	wooClient := &stubWooClient{}
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 1), &stubOrdersSalesOrderRepo{findByIDResult: order}, &stubShipmentRepo{},
		&stubCarrierOverrideRepo{}, &stubConnectionRepo{}, origins, &stubWooClientFactory{client: wooClient},
		testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})

	err := uc.Execute(context.Background(), "so-1")

	require.NoError(t, err)
	assert.Empty(t, wooClient.updateOrderStatusCalls)
}

// COM-15: this used to return nil -- the event was acked and the status
// never reached Woo, with no retry and no dead letter.
func TestPushSalesOrderStatusToChannels_wooOrderWithNoConnection_failsSoItIsRetried(t *testing.T) {
	order := &omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusOnHold}
	origins := &stubOriginReader{byOrder: map[string]integrationsDomain.SalesOrderOrigin{
		"so-1": {SalesOrderID: "so-1", Origin: integrationsDomain.OriginWooCommerce, ExternalOrderID: "501"},
	}}
	wooClient := &stubWooClient{}
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 2), &stubOrdersSalesOrderRepo{findByIDResult: order}, &stubShipmentRepo{},
		&stubCarrierOverrideRepo{}, &stubConnectionRepo{}, origins, &stubWooClientFactory{client: wooClient},
		testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})

	err := uc.Execute(context.Background(), "so-1")

	require.ErrorIs(t, err, channelsDomain.ErrOrderChannelUnresolved)
	assert.Empty(t, wooClient.updateOrderStatusCalls)
}

// An order without an origin row (should not exist) is retried too, never
// silently acked.
func TestPushSalesOrderStatusToChannels_anOrderWithNoOriginFails(t *testing.T) {
	order := &omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusOnHold}
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 1), &stubOrdersSalesOrderRepo{findByIDResult: order}, &stubShipmentRepo{},
		&stubCarrierOverrideRepo{}, &stubConnectionRepo{}, &stubOriginReader{}, &stubWooClientFactory{client: &stubWooClient{}},
		testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})

	err := uc.Execute(context.Background(), "so-1")

	require.ErrorIs(t, err, integrationsDomain.ErrSalesOrderOriginNotFound)
}

// The order's origin decides where the status goes: the connection and the
// Woo order id it was imported under.
func TestPushSalesOrderStatusToChannels_pushesThroughTheConnectionTheOrderCameFrom(t *testing.T) {
	order := &omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusCompleted}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: "conn-2", ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	origins := shopOrigins(integrationsDomain.OriginWooCommerce, "conn-2", map[string]string{"so-1": "777"})
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 3), &stubOrdersSalesOrderRepo{findByIDResult: order}, &stubShipmentRepo{},
		&stubCarrierOverrideRepo{}, connRepo, origins, &stubWooClientFactory{client: wooClient},
		testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})

	require.NoError(t, uc.Execute(context.Background(), "so-1"))

	assert.Equal(t, []string{"conn-2"}, connRepo.findByIDCalls)
	require.Len(t, wooClient.updateOrderStatusCalls, 1)
	assert.Equal(t, "777", wooClient.updateOrderStatusCalls[0].externalOrderID)
}

func TestPushSalesOrderStatusToChannels_propagatesWooClientError(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusCompleted,
	}
	salesOrderRepo := &stubOrdersSalesOrderRepo{findByIDResult: order}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{updateOrderStatusErr: errors.New("woo unreachable")}
	wooFactory := &stubWooClientFactory{client: wooClient}
	uc := newPushSalesOrderStatusUseCase(t, 2, salesOrderRepo, connRepo, wooFactory)

	err = uc.Execute(context.Background(), "so-1")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "woo unreachable")
}

func TestPushSalesOrderStatus_shipmentNoteIsInTheCompanyLanguage(t *testing.T) {
	connID := "conn-1"
	order := &omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusShipped,
	}
	shipmentRepo := &stubShipmentRepo{bySalesOrder: map[string][]shippingDomain.Shipment{
		"so-1": {{ID: "ship-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SMYPA1"}},
	}}
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "consumer-secret")
	require.NoError(t, err)
	connRepo := &stubConnectionRepo{conn: &integrationsDomain.Connection{ID: connID, ConsumerSecretEncrypted: encrypted}}
	wooClient := &stubWooClient{}
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 5), &stubOrdersSalesOrderRepo{findByIDResult: order}, shipmentRepo,
		&stubCarrierOverrideRepo{}, connRepo, wooOrigins(map[string]string{"so-1": "501"}), &stubWooClientFactory{client: wooClient}, testEncryptionSecret, &eventrecordtest.Outbox{},
		&stubTenantSettings{language: locale.Dutch})

	require.NoError(t, uc.Execute(context.Background(), "so-1"))

	require.Len(t, wooClient.addOrderNoteCalls, 1)
	assert.Equal(t, "Verzonden met PostNL, track & trace 3SMYPA1", wooClient.addOrderNoteCalls[0].note)
}

// A status event for an order deleted before the consumer ran has nothing
// to push: it finishes cleanly instead of being retried five times and then
// dead-lettered.
func TestPushSalesOrderStatusToChannels_deletedOrder_isNothingToPush(t *testing.T) {
	wooClient := &stubWooClient{}
	uc := appchannels.NewPushSalesOrderStatusToChannelsUseCase(newMockGormDB(t, 1), &stubOrdersSalesOrderRepo{findByIDErr: omsDomain.ErrSalesOrderNotFound}, &stubShipmentRepo{},
		&stubCarrierOverrideRepo{}, &stubConnectionRepo{}, &stubOriginReader{}, &stubWooClientFactory{client: wooClient},
		testEncryptionSecret, &eventrecordtest.Outbox{}, &stubTenantSettings{})

	err := uc.Execute(context.Background(), "deleted-order")

	require.NoError(t, err)
	assert.Empty(t, wooClient.updateOrderStatusCalls)
}
