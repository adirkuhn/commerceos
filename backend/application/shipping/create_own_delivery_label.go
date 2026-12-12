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

// CreateOwnDeliveryLabelInput is the order to label, who asks, and the
// address staff confirmed for it. Without a Recipient the order's own
// address goes on the label; the order itself is never changed. Packages
// is how many packages go to the recipient, one label each; 0 means one.
type CreateOwnDeliveryLabelInput struct {
	SalesOrderID string
	UserID       string
	Recipient    *RecipientInput
	Packages     int
}

func (uc *CreateOwnDeliveryLabelUseCase) Execute(ctx context.Context, in CreateOwnDeliveryLabelInput) (*shippingDomain.Shipment, error) {
	salesOrderID, userID := in.SalesOrderID, in.UserID
	if r := in.Recipient; r != nil && (blank(r.Person) || blank(r.Street) || blank(r.City) || blank(r.CC)) {
		return nil, fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrMissingRecipient)
	}
	packages := max(in.Packages, 1)
	if in.Packages < 0 || packages > shippingDomain.MaxOwnLabelPackages {
		return nil, fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrOwnLabelPackages)
	}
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
		to := ownRecipientOf(order, in.Recipient)
		label := ownLabelFor(order, to, shippingDomain.OwnDeliveryBarcode(order.Number, seq), addresses.Sender, string(settings.Language))
		label.Packages = packages
		pdf, err := uc.renderer.RenderOwnDeliveryLabel(label)
		if err != nil {
			return err
		}
		created = ownShipmentFor(order, to, label, tenant.IDFromContext(ctx))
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

// ownRecipient is who the own label goes to, as it is printed and stored.
type ownRecipient struct {
	RecipientInput
	Lines []string
}

// ownRecipientOf is the address staff confirmed (r), its phone and email
// the order's where none was given; without one, the order's own address.
func ownRecipientOf(o *omsDomain.SalesOrder, r *RecipientInput) ownRecipient {
	name, a, phone := recipientOf(o)
	if r == nil {
		return ownRecipient{
			RecipientInput: RecipientInput{Person: name, Company: a.Company, Street: a.Address1, PostalCode: a.Postcode, City: a.City, CC: a.Country, Email: o.Billing.Email, Phone: phone},
			Lines:          []string{a.Company, a.Address1, a.Address2, strings.TrimSpace(a.Postcode + " " + a.City), a.Country},
		}
	}
	to := ownRecipient{RecipientInput: *r}
	to.Phone = firstNonBlank(r.Phone, phone)
	to.Email = firstNonBlank(r.Email, o.Billing.Email)
	to.Lines = []string{r.Company, strings.Join(strings.Fields(strings.Join([]string{r.Street, r.Number, r.NumberSuffix}, " ")), " "),
		strings.TrimSpace(r.PostalCode + " " + r.City), r.CC}
	return to
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func ownLabelFor(o *omsDomain.SalesOrder, to ownRecipient, barcode string, sender *integrationsDomain.CarrierAddress, language string) shippingDomain.OwnDeliveryLabel {
	l := shippingDomain.OwnDeliveryLabel{
		Language: language, OrderNumber: o.Number, Barcode: barcode,
		RecipientName: to.Person, RecipientPhone: to.Phone, RecipientLines: to.Lines,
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

func ownShipmentFor(o *omsDomain.SalesOrder, to ownRecipient, l shippingDomain.OwnDeliveryLabel, tenantID string) *shippingDomain.Shipment {
	return &shippingDomain.Shipment{
		TenantID: tenantID, SalesOrderID: o.ID, ConnectionID: shippingDomain.OwnDeliveryConnectionID,
		Carrier: shippingDomain.CarrierOwnDelivery, ExternalShipmentID: l.Barcode, Barcode: l.Barcode,
		StatusMain: "registered", LabelFormat: shippingDomain.LabelFormatPDF, PackageType: shippingDomain.PackageTypePackage,
		RecipientPerson: to.Person, RecipientCompany: to.Company, RecipientStreet: to.Street,
		RecipientNumber: to.Number, RecipientNumberSuffix: to.NumberSuffix,
		RecipientPostalCode: to.PostalCode, RecipientCity: to.City, RecipientCC: to.CC,
		RecipientEmail: to.Email, RecipientPhone: to.Phone,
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
