// Package shipping is the Gin adapter for the MyParcel shipping-label
// module -- thin per CLAUDE.md: parse request, call the use case, map the
// result/error to a response. No business logic here.
package shipping

import (
	"context"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/infrastructure/myparcel"
	"github.com/adirkuhn/commerceos/infrastructure/pdok"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// The interfaces below are each satisfied by the real use case
// (application/shipping / application/integrations), narrowed to just
// Execute so the handler can be unit tested with stubs.
type connectMyParcelUseCase interface {
	Execute(ctx context.Context, in appintegrations.ConnectMyParcelInput) (*integrationsDomain.Connection, error)
}
type registerWebhookUseCase interface {
	Execute(ctx context.Context, connectionID string) error
}
type getSettingsUseCase interface {
	Execute(ctx context.Context, connectionID string) (*appshipping.ShippingSettingsResult, error)
}
type updateSettingsUseCase interface {
	Execute(ctx context.Context, in appshipping.UpdateShippingSettingsInput) (*shippingDomain.ShippingConnectionSettings, error)
}
type upsertOverrideUseCase interface {
	Execute(ctx context.Context, in appshipping.UpsertCarrierOverrideInput) (*shippingDomain.ShippingCarrierOverride, error)
}
type createShipmentUseCase interface {
	Execute(ctx context.Context, in appshipping.CreateShipmentInput) (*shippingDomain.Shipment, error)
}
type getLabelUseCase interface {
	Execute(ctx context.Context, shipmentID, size string) (*integrationsDomain.LabelResult, error)
}
type listShipmentsUseCase interface {
	Execute(ctx context.Context, salesOrderID string) ([]shippingDomain.Shipment, error)
}
type exportMyParcelOrderUseCase interface {
	Execute(ctx context.Context, in appshipping.ExportMyParcelOrderInput) (*shippingDomain.MyParcelFulfilmentOrder, error)
}
type listTrackingEventsUseCase interface {
	Execute(ctx context.Context, shipmentID string) ([]shippingDomain.ShipmentStatusEvent, error)
}
type refreshTrackingUseCase interface {
	Execute(ctx context.Context, shipmentID string) (shippingDomain.ShipmentStatusEvent, error)
}
type lookupAddressUseCase interface {
	Execute(ctx context.Context, postalCode, houseNumber string) (*shippingDomain.AddressLookupResult, error)
}
type getDeliveryPriceEstimateUseCase interface {
	Execute(ctx context.Context, in appshipping.GetDeliveryPriceEstimateInput) ([]shippingDomain.DeliveryPriceOption, error)
}
type cancelShipmentUseCase interface {
	Execute(ctx context.Context, in appshipping.CancelShipmentInput) (*appshipping.CancelShipmentResult, error)
}
type getShipmentUseCase interface {
	Execute(ctx context.Context, id string) (*shippingDomain.Shipment, error)
}

// Handler implements genshipping.ServerInterface.
type Handler struct {
	connect             connectMyParcelUseCase
	registerWebhook     registerWebhookUseCase
	getSettings         getSettingsUseCase
	updateSettings      updateSettingsUseCase
	upsertOverride      upsertOverrideUseCase
	createShipment      createShipmentUseCase
	getLabel            getLabelUseCase
	listShipments       listShipmentsUseCase
	exportMyParcelOrder exportMyParcelOrderUseCase
	listTrackingEvents  listTrackingEventsUseCase
	refreshTracking     refreshTrackingUseCase
	lookupAddress       lookupAddressUseCase
	cancelShipment      cancelShipmentUseCase
	getDeliveryEstimate getDeliveryPriceEstimateUseCase
	ownDeliveryLabel    createOwnDeliveryLabelUseCase
	getShipment         getShipmentUseCase
	carrierEvents       readCarrierEventsUseCase
	*PreferencesHandler
	*PostNLHandler
}

func NewHandler(
	connect connectMyParcelUseCase,
	registerWebhook registerWebhookUseCase,
	getSettings getSettingsUseCase,
	updateSettings updateSettingsUseCase,
	upsertOverride upsertOverrideUseCase,
	createShipment createShipmentUseCase,
	getLabel getLabelUseCase,
	listShipments listShipmentsUseCase,
	exportMyParcelOrder exportMyParcelOrderUseCase,
	listTrackingEvents listTrackingEventsUseCase,
	refreshTracking refreshTrackingUseCase,
	lookupAddress lookupAddressUseCase,
	cancelShipment cancelShipmentUseCase,
	getDeliveryEstimate getDeliveryPriceEstimateUseCase,
	preferences *PreferencesHandler,
	postnl *PostNLHandler,
	getShipment getShipmentUseCase,
) *Handler {
	return &Handler{
		connect: connect, registerWebhook: registerWebhook, getSettings: getSettings, updateSettings: updateSettings,
		upsertOverride: upsertOverride, createShipment: createShipment, getLabel: getLabel, listShipments: listShipments,
		exportMyParcelOrder: exportMyParcelOrder, listTrackingEvents: listTrackingEvents, refreshTracking: refreshTracking,
		lookupAddress: lookupAddress, cancelShipment: cancelShipment, getDeliveryEstimate: getDeliveryEstimate,
		PreferencesHandler: preferences, PostNLHandler: postnl, getShipment: getShipment,
	}
}

// Register is the production wiring.
func Register(rg gin.IRouter, db *gorm.DB, encryptionSecret, publicAPIBaseURL string) {
	// Own-delivery shipments go through a built-in connection with no stored row.
	connRepo := carriers.WithOwnDeliveryConnection(repositories.NewConnectionRepo(db), encryptionSecret)
	settingsRepo := repositories.NewShippingConnectionSettingsRepo(db)
	tenantSettingsRepo := repositories.NewTenantSettingsRepo(db)
	overrideRepo := repositories.NewShippingCarrierOverrideRepo(db)
	shipmentRepo := repositories.NewShipmentRepo(db)
	statusEventRepo := repositories.NewShipmentStatusEventRepo(db)
	carrierEventRepo := repositories.NewCarrierEventRepo()
	fulfilmentOrderRepo := repositories.NewMyParcelFulfilmentOrderRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	preferencesRepo := repositories.NewShippingPreferencesRepo(db)
	labelRepo := repositories.NewShipmentLabelRepo(db)
	addressResolver := appshipping.NewShipmentAddressResolver(preferencesRepo, repositories.NewCompanyProfileRepo(db))
	myParcelFactory := myparcel.NewClientFactory()
	carrierFactory := carriers.NewDefaultRegistry()
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	lineItemRepo := repositories.NewSalesOrderLineItemRepo(db)
	skuRepo := repositories.NewSKURepo(db)
	recordActivity := appoms.NewRecordSalesOrderActivityUseCase(db, salesOrderRepo, repositories.NewSalesOrderActivityRepo(db), outboxRepo)
	exportMyParcelOrderUC := appshipping.NewExportMyParcelOrderUseCase(db, connRepo, settingsRepo, fulfilmentOrderRepo, salesOrderRepo, lineItemRepo, myParcelFactory, encryptionSecret, recordActivity, outboxRepo)
	ownDeliveryMethods := appshipping.NewMappedOwnDeliveryMethods(db, repositories.NewMethodMappingRepo(db), preferencesRepo)
	ownDeliveryCheck := appshipping.NewOwnDeliveryCheck(db, salesOrderRepo, ownDeliveryMethods,
		appsettings.NewModuleGate(db, repositories.NewModuleRepo(db)))

	h := NewHandler(
		appintegrations.NewConnectMyParcelUseCase(db, connRepo, settingsRepo, outboxRepo, encryptionSecret),
		appshipping.NewRegisterMyParcelWebhookUseCase(db, connRepo, myParcelFactory, encryptionSecret, publicAPIBaseURL),
		appshipping.NewGetShippingSettingsUseCase(db, settingsRepo, overrideRepo),
		appshipping.NewUpdateShippingSettingsUseCase(db, settingsRepo, outboxRepo),
		appshipping.NewUpsertCarrierOverrideUseCase(db, overrideRepo, outboxRepo),
		appshipping.NewOwnDeliveryLabelGuard(
			appshipping.NewCreateShipmentUseCase(db, connRepo, settingsRepo, overrideRepo, shipmentRepo, carrierFactory, encryptionSecret, recordActivity, tenantSettingsRepo, salesOrderRepo, exportMyParcelOrderUC, lineItemRepo, skuRepo, outboxRepo, addressResolver, labelRepo),
			ownDeliveryCheck,
		),
		appshipping.NewGetShipmentLabelUseCase(db, shipmentRepo, connRepo, settingsRepo, carrierFactory, encryptionSecret, labelRepo),
		appshipping.NewListShipmentsForOrderUseCase(db, shipmentRepo, overrideRepo),
		appshipping.NewOwnDeliveryExportGuard(exportMyParcelOrderUC, ownDeliveryCheck),
		appshipping.NewListShipmentTrackingEventsUseCase(db, statusEventRepo),
		appshipping.NewRefreshShipmentTrackingUseCase(db, shipmentRepo, statusEventRepo, connRepo, salesOrderRepo, carrierFactory, encryptionSecret).
			WithCarrierEvents(carrierEventRepo),
		appshipping.NewLookupAddressUseCase(pdok.NewClient(pdok.Config{})),
		appshipping.NewCancelShipmentUseCase(db, connRepo, shipmentRepo, carrierFactory, encryptionSecret, recordActivity, outboxRepo),
		appshipping.NewGetDeliveryPriceEstimateUseCase(db, connRepo, carrierFactory, encryptionSecret),
		NewPreferencesHandler(
			appshipping.NewListShippingConnectionsUseCase(db, connRepo, preferencesRepo, carrierFactory, addressResolver),
			appshipping.NewSetDefaultShippingConnectionUseCase(db, connRepo, preferencesRepo, carrierFactory, outboxRepo),
			appshipping.NewGetShippingAddressesUseCase(db, preferencesRepo, repositories.NewCompanyProfileRepo(db)),
			appshipping.NewUpdateShippingAddressesUseCase(db, preferencesRepo, outboxRepo),
		),
		NewPostNLHandler(
			appintegrations.NewConnectPostNLUseCase(db, connRepo, settingsRepo, overrideRepo, repositories.NewSyncScheduleRepo(db), outboxRepo, encryptionSecret),
			appintegrations.NewGetPostNLConnectionUseCase(db, connRepo),
			appintegrations.NewUpdatePostNLConnectionUseCase(db, connRepo, encryptionSecret, outboxRepo),
		),
		appshipping.NewGetShipmentUseCase(db, shipmentRepo, overrideRepo),
	)
	h.WithOwnDeliveryLabel(appshipping.NewCreateOwnDeliveryLabelUseCase(db, salesOrderRepo, ownDeliveryMethods, preferencesRepo, shipmentRepo, labelRepo,
		addressResolver, tenantSettingsRepo, docpdf.DeliveryLabelRenderer{}, outboxRepo, recordActivity))
	h.WithCarrierEvents(appshipping.NewReadCarrierEventsUseCase(db, shipmentRepo, statusEventRepo, connRepo, salesOrderRepo, carrierFactory,
		encryptionSecret, outboxRepo, repositories.NewShipmentMessageStageRepo(), carrierEventRepo))
	genshipping.RegisterHandlersWithOptions(rg, h, genshipping.GinServerOptions{})
}
