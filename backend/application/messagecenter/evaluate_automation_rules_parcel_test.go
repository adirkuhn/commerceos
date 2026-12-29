package messagecenter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fixedTracking struct{ s mcDomain.TrackingSettings }

func (f fixedTracking) Get(context.Context) (mcDomain.TrackingSettings, error) { return f.s, nil }

type parcelCase struct {
	key      string
	stage    string
	shipment string
	origin   integrationsDomain.Origin
	tracking *mcDomain.TrackingSettings
	customer customersDomain.Customer
}

// parcelRun sends the built-in parcel message key (English) for one
// stage event of shipment on order-1, which has two parcels.
func parcelRun(t *testing.T, c parcelCase) (*fakeEmailClient, *fakeEvolutionAPIClient) {
	t.Helper()
	d, ok := mcDomain.DefaultTemplateFor(c.key, locale.English)
	require.True(t, ok)
	tpl := d.Template
	tpl.ID = "template-1"
	rule := d.Rule
	rule.ID, rule.TemplateID = "rule-1", "template-1"
	email, evo := &fakeEmailClient{}, &fakeEvolutionAPIClient{}
	c.customer.ID, c.customer.FirstName, c.customer.Email = "cust-1", "Ana", "ana@example.com"
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo:     &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"template-1": tpl}},
		salesOrders:  &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {ID: "order-1", Number: "1042", CustomerID: strPtr("cust-1")}}},
		customers:    &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": c.customer}},
		conns:        &fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		shipments: map[string][]shippingDomain.Shipment{"order-1": {
			{ID: "s-2", Carrier: shippingDomain.CarrierDHLForYou, Barcode: "JVGL0002", TrackingURL: "https://track.example/JVGL0002", Status: 7},
			{ID: "s-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SABC0001", TrackingURL: "https://track.example/3SABC0001", Status: 7},
		}},
		origin:    c.origin,
		evoClient: evo, emailClient: email, history: &recordedEmails{},
	})
	if c.tracking != nil {
		uc = uc.WithTrackingSettings(fixedTracking{*c.tracking})
	}
	require.NoError(t, uc.Execute(context.Background(), mcDomain.TriggerShipmentStage, "evt-1", map[string]any{
		"entity_id": c.shipment, "data": map[string]any{
			"sales_order_id": "order-1", "stage": c.stage, "status_code": float64(7), "status_main": "delivered",
			"message_key": c.shipment + ":" + c.stage,
		}}))
	return email, evo
}

func both() customersDomain.Customer { return withPhone(customersDomain.TrackingBoth) }

// #343: each parcel's message names that parcel: its carrier, barcode and
// link, though the order has two.
func TestParcelMessage_namesItsOwnParcel(t *testing.T) {
	email, evo := parcelRun(t, parcelCase{key: mcDomain.DefaultShipmentDelivered, stage: "delivered", shipment: "s-1", origin: integrationsDomain.OriginInternal, customer: both()})
	require.Len(t, email.sent, 1)
	assert.Contains(t, email.sent[0].HTMLBody, "3SABC0001")
	assert.Contains(t, email.sent[0].HTMLBody, "https://track.example/3SABC0001")
	assert.NotContains(t, email.sent[0].HTMLBody, "JVGL0002")
	assert.Contains(t, evo.sentBody, "PostNL · 3SABC0001")
	assert.Contains(t, evo.sentBody, "https://track.example/3SABC0001")

	email, evo = parcelRun(t, parcelCase{key: mcDomain.DefaultShipmentDelivered, stage: "delivered", shipment: "s-2", origin: integrationsDomain.OriginInternal, customer: both()})
	require.Len(t, email.sent, 1)
	assert.Contains(t, email.sent[0].HTMLBody, "JVGL0002")
	assert.Contains(t, evo.sentBody, "JVGL0002")
}

// Exactly one WhatsApp message on delivery, the stage's own; none for
// another stage's rule.
func TestParcelMessage_onlyItsStage(t *testing.T) {
	email, evo := parcelRun(t, parcelCase{key: mcDomain.DefaultShipmentOutForDelivery, stage: "delivered", shipment: "s-1", origin: integrationsDomain.OriginInternal, customer: both()})
	assert.Empty(t, email.sent)
	assert.Empty(t, evo.sentTo)
}

// A customer without a WhatsApp number hears by email.
func TestParcelMessage_noPhoneByEmail(t *testing.T) {
	email, evo := parcelRun(t, parcelCase{key: mcDomain.DefaultShipmentPickupReady, stage: "pickup_ready", shipment: "s-1", origin: integrationsDomain.OriginInternal,
		customer: customersDomain.Customer{TrackingChannel: customersDomain.TrackingWhatsApp}})
	require.Len(t, email.sent, 1)
	assert.Contains(t, email.sent[0].Subject, "ready for pickup")
	assert.Empty(t, evo.sentTo)
}

// WooCommerce orders get the parcel messages once the shop switches them
// on; Bol orders never (Bol tells its customers).
func TestParcelMessage_wooCommerceOnlyWhenSwitchedOn(t *testing.T) {
	run := func(origin integrationsDomain.Origin, tracking *mcDomain.TrackingSettings) int {
		email, _ := parcelRun(t, parcelCase{key: mcDomain.DefaultShipmentDelivered, stage: "delivered", shipment: "s-1", origin: origin, tracking: tracking,
			customer: withPhone(customersDomain.TrackingEmail)})
		return len(email.sent)
	}
	assert.Equal(t, 0, run(integrationsDomain.OriginWooCommerce, nil), "off unless switched on")
	assert.Equal(t, 0, run(integrationsDomain.OriginWooCommerce, &mcDomain.TrackingSettings{}))
	assert.Equal(t, 1, run(integrationsDomain.OriginWooCommerce, &mcDomain.TrackingSettings{WooCommerce: true}))
	assert.Equal(t, 0, run(integrationsDomain.OriginBol, &mcDomain.TrackingSettings{WooCommerce: true}))
	assert.Equal(t, 1, run(integrationsDomain.OriginManual, nil))
}

var _ = appmc.NewEvaluateAutomationRulesUseCase
