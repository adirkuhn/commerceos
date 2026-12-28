package messagecenter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// trackingRun sends one shipment status message, by email and WhatsApp,
// to cust; it gives what went by email and by WhatsApp, and the history.
func trackingRun(t *testing.T, subject string, cust customersDomain.Customer, whatsappConnected bool) (*fakeEmailClient, *fakeEvolutionAPIClient, *recordedEmails) {
	t.Helper()
	rule := mcDomain.AutomationRule{ID: "rule-1", TriggerSubject: subject, TemplateID: "template-1", Enabled: true}
	template := mcDomain.MessageTemplate{ID: "template-1", Channels: []messaging.Channel{messaging.ChannelEmail, messaging.ChannelWhatsApp}, Enabled: true,
		Subject: "Your parcel", Body: "Hi {{customer_name}}, your parcel is on its way."}
	var conns []integrationsDomain.Connection
	if whatsappConnected {
		conns = []integrationsDomain.Connection{whatsappConnection(t)}
	}
	email, evo, history := &fakeEmailClient{}, &fakeEvolutionAPIClient{}, &recordedEmails{}
	cust.ID, cust.FirstName, cust.Email = "cust-1", "Ana", "ana@example.com"
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo:     &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"template-1": template}},
		salesOrders:  &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {ID: "order-1", CustomerID: strPtr("cust-1")}}},
		customers:    &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": cust}},
		conns:        &fakeConnectionRepo{conns: conns},
		evoClient:    evo, emailClient: email, history: history,
	})
	require.NoError(t, uc.Execute(context.Background(), subject, "evt-1", map[string]any{
		"sales_order_id": "order-1", "kind": "shipment_status", "status_code": float64(3), "status_main": "shipped"}))
	return email, evo, history
}

const shipmentStatus = "shipping.shipment.fulfillment_signal"

func withPhone(ch customersDomain.TrackingChannel) customersDomain.Customer {
	return customersDomain.Customer{PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone, TrackingChannel: ch}
}

// #344: a tracking message goes the way the customer chose.
func TestTracking_followsTheCustomersChoice(t *testing.T) {
	email, evo, _ := trackingRun(t, shipmentStatus, withPhone(customersDomain.TrackingBoth), true)
	assert.Len(t, email.sent, 1, "both: email")
	assert.Equal(t, "31612345678", evo.sentTo, "both: WhatsApp")

	email, evo, _ = trackingRun(t, shipmentStatus, withPhone(customersDomain.TrackingEmail), true)
	assert.Len(t, email.sent, 1)
	assert.Empty(t, evo.sentTo, "email only: no WhatsApp")

	email, evo, history := trackingRun(t, shipmentStatus, withPhone(customersDomain.TrackingWhatsApp), true)
	assert.Empty(t, email.sent, "WhatsApp only: no email")
	assert.Equal(t, "31612345678", evo.sentTo)
	var reasons []string
	for _, e := range history.got {
		if e.Status == mcDomain.SentEmailSkipped {
			reasons = append(reasons, e.Reason)
		}
	}
	assert.Equal(t, []string{mcDomain.SkipChoseWhatsApp}, reasons, "the history says why no email went")
}

func TestTracking_withoutAChoiceByEmail(t *testing.T) {
	email, evo, _ := trackingRun(t, shipmentStatus, withPhone(""), true)
	assert.Len(t, email.sent, 1)
	assert.Empty(t, evo.sentTo)
}

func TestTracking_WhatsAppNotConnectedFallsBackToEmail(t *testing.T) {
	email, evo, _ := trackingRun(t, shipmentStatus, withPhone(customersDomain.TrackingWhatsApp), false)
	assert.Len(t, email.sent, 1, "told by email instead")
	assert.Empty(t, evo.sentTo)
}

func TestTracking_anUnconfirmedNumberIsNeverUsed(t *testing.T) {
	c := customersDomain.Customer{PhoneE164: "31612345678", TrackingChannel: customersDomain.TrackingWhatsApp}
	email, evo, _ := trackingRun(t, shipmentStatus, c, true)
	assert.Len(t, email.sent, 1, "by email instead")
	assert.Empty(t, evo.sentTo)

	// Nor for a message that is not about tracking.
	_, evo, _ = trackingRun(t, "oms.sales_order.status_changed", c, true)
	assert.Empty(t, evo.sentTo)
}

// Order messages are not tracking messages: the choice does not apply.
func TestTracking_orderMessagesKeepTheirChannels(t *testing.T) {
	email, evo, _ := trackingRun(t, "oms.sales_order.status_changed", withPhone(customersDomain.TrackingWhatsApp), true)
	assert.Len(t, email.sent, 1)
	assert.Equal(t, "31612345678", evo.sentTo)
}
