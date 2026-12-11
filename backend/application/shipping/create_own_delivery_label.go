package shipping

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type ownLabelOrders interface {
	FindByID(ctx context.Context, id string) (*omsDomain.SalesOrder, error)
}

type ownLabelShipments interface {
	FindBySalesOrderID(ctx context.Context, salesOrderID string) ([]shippingDomain.Shipment, error)
	Create(ctx context.Context, s *shippingDomain.Shipment) error
}

type ownLabelStore interface {
	Save(ctx context.Context, l *shippingDomain.ShipmentLabel) error
}

type ownLabelSettings interface {
	Get(ctx context.Context) (*settingsDomain.TenantSettings, error)
}

type ownDeliveryMethodsReader interface {
	OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error)
}

type ownLabelPreferences interface {
	Get(ctx context.Context) (*shippingDomain.ShippingPreferences, error)
}

// CreateOwnDeliveryLabelUseCase makes the label for an order the shop
// delivers itself: an appointment, an own-delivery shipping method, or any
// other order staff pick own delivery for while that provider is on. It is
// an A6 PDF stored with a shipment on the built-in own-delivery
// connection, so printing, reprinting and cancelling go the usual way.
// An order that already has an active own label gets that one back.
type CreateOwnDeliveryLabelUseCase struct {
	db         *gorm.DB
	orders     ownLabelOrders
	ownMethods ownDeliveryMethodsReader
	prefs      ownLabelPreferences
	shipments  ownLabelShipments
	labels     ownLabelStore
	addresses  shipmentAddressSource
	settings   ownLabelSettings
	renderer   shippingDomain.OwnDeliveryLabelRenderer
	outbox     eventrecord.Enqueuer
	activity   recordActivityUC
	now        func() time.Time
}

func NewCreateOwnDeliveryLabelUseCase(db *gorm.DB, orders ownLabelOrders, ownMethods ownDeliveryMethodsReader, prefs ownLabelPreferences, shipments ownLabelShipments, labels ownLabelStore,
	addresses shipmentAddressSource, settings ownLabelSettings, renderer shippingDomain.OwnDeliveryLabelRenderer, outbox eventrecord.Enqueuer, activity recordActivityUC,
) *CreateOwnDeliveryLabelUseCase {
	return &CreateOwnDeliveryLabelUseCase{db: db, orders: orders, ownMethods: ownMethods, prefs: prefs, shipments: shipments, labels: labels,
		addresses: addresses, settings: settings, renderer: renderer, outbox: outbox, activity: activity, now: time.Now}
}

func (uc *CreateOwnDeliveryLabelUseCase) Execute(ctx context.Context, salesOrderID, userID string) (*shippingDomain.Shipment, error) {
	methods, err := uc.ownMethods.OwnDeliveryMethods(ctx)
	if err != nil {
		return nil, fmt.Errorf("createOwnDeliveryLabel: %w", err)
	}
	var created *shippingDomain.Shipment
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.orders.FindByID(ctx, salesOrderID)
		if err != nil {
			return err
		}
		if !order.IsOwnDelivery(methods) {
			prefs, err := uc.prefs.Get(ctx)
			if err != nil {
				return err
			}
			if !prefs.ProviderOn(string(shippingDomain.ProviderInternal)) {
				return shippingDomain.ErrOwnDeliveryOff
			}
		}
		existing, err := uc.shipments.FindBySalesOrderID(ctx, salesOrderID)
		if err != nil {
			return err
		}
		seq := 1
		for _, s := range existing {
			if !s.IsOwnDelivery() {
				continue
			}
			if s.IsActive() {
				created = &s
				return nil
			}
			seq++
		}
		addresses, err := uc.addresses.Resolve(ctx)
		if err != nil {
			return err
		}
		settings, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		label := ownLabelFor(order, shippingDomain.OwnDeliveryBarcode(order.Number, seq), addresses.Sender, string(settings.Language))
		pdf, err := uc.renderer.RenderOwnDeliveryLabel(label)
		if err != nil {
			return err
		}
		created = ownShipmentFor(order, label, tenant.IDFromContext(ctx))
		if err := uc.shipments.Create(ctx, created); err != nil {
			return err
		}
		if err := uc.labels.Save(ctx, &shippingDomain.ShipmentLabel{
			ShipmentID: created.ID, TenantID: created.TenantID, ContentType: "application/pdf", Data: pdf, CreatedAt: uc.now(),
		}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ShipmentCreated, created.ID, eventrecord.Data{
			"sales_order_id": created.SalesOrderID, "connection_id": created.ConnectionID, "carrier": int(created.Carrier),
			"external_shipment_id": created.ExternalShipmentID, "barcode": created.Barcode,
			"package_type": int(created.PackageType), "insured": false,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("createOwnDeliveryLabel: %w", err)
	}
	uc.recordActivity(ctx, salesOrderID, userID, created.Barcode)
	return created, nil
}

func (uc *CreateOwnDeliveryLabelUseCase) recordActivity(ctx context.Context, salesOrderID, userID, barcode string) {
	if uc.activity == nil {
		return
	}
	if _, err := uc.activity.Execute(ctx, appoms.RecordSalesOrderActivityInput{
		SalesOrderID: salesOrderID, UserID: userID, ActivityType: omsDomain.ActivityTypeShipmentCreated,
		Summary: "Own delivery label created", Metadata: map[string]any{"barcode": barcode, "provider": string(shippingDomain.ProviderInternal)},
	}); err != nil {
		log.Printf("createOwnDeliveryLabel: record activity for %s: %v", salesOrderID, err)
	}
}

// recipientOf is the order's shipping address, its billing one where the
// shipping one has no name or phone.
func recipientOf(o *omsDomain.SalesOrder) (name string, a omsDomain.Address, phone string) {
	a = o.Shipping
	if strings.TrimSpace(a.Address1) == "" {
		a = o.Billing
	}
	name = strings.TrimSpace(a.FirstName + " " + a.LastName)
	if name == "" {
		name = strings.TrimSpace(o.Billing.FirstName + " " + o.Billing.LastName)
	}
	phone = a.Phone
	if phone == "" {
		phone = o.Billing.Phone
	}
	return name, a, phone
}

func ownLabelFor(o *omsDomain.SalesOrder, barcode string, sender *integrationsDomain.CarrierAddress, language string) shippingDomain.OwnDeliveryLabel {
	name, a, phone := recipientOf(o)
	l := shippingDomain.OwnDeliveryLabel{
		Language: language, OrderNumber: o.Number, Barcode: barcode,
		RecipientName: name, RecipientPhone: phone,
		RecipientLines: []string{a.Company, a.Address1, a.Address2, strings.TrimSpace(a.Postcode + " " + a.City), a.Country},
	}
	if d := o.LocalDelivery; d != nil {
		l.DeliveryDate, l.SlotStart, l.SlotEnd = d.Date, d.Slot.Start, d.Slot.End
	}
	if sender != nil {
		l.SenderLines = []string{firstNonBlank(sender.Company, sender.Person),
			strings.TrimSpace(strings.Join([]string{sender.Street, sender.Number, sender.NumberSuffix}, " ")),
			strings.TrimSpace(sender.PostalCode + " " + sender.City)}
	}
	return l
}

func ownShipmentFor(o *omsDomain.SalesOrder, l shippingDomain.OwnDeliveryLabel, tenantID string) *shippingDomain.Shipment {
	_, a, _ := recipientOf(o)
	return &shippingDomain.Shipment{
		TenantID: tenantID, SalesOrderID: o.ID, ConnectionID: shippingDomain.OwnDeliveryConnectionID,
		Carrier: shippingDomain.CarrierOwnDelivery, ExternalShipmentID: l.Barcode, Barcode: l.Barcode,
		StatusMain: "registered", LabelFormat: shippingDomain.LabelFormatPDF, PackageType: shippingDomain.PackageTypePackage,
		RecipientPerson: l.RecipientName, RecipientCompany: a.Company, RecipientStreet: a.Address1,
		RecipientPostalCode: a.Postcode, RecipientCity: a.City, RecipientCC: a.Country,
		RecipientEmail: o.Billing.Email, RecipientPhone: l.RecipientPhone,
	}
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
