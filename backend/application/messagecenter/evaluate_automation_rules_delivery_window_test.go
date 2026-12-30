package messagecenter_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// 17:15-19:45 in Amsterdam, summer time.
func amsterdamWindow(t *testing.T) *deliverywindow.Window {
	t.Helper()
	w, ok := deliverywindow.New(time.Date(2026, 7, 15, 15, 15, 0, 0, time.UTC), time.Date(2026, 7, 15, 17, 45, 0, 0, time.UTC), "expected", "Europe/Amsterdam")
	require.True(t, ok)
	return &w
}

type windowCase struct {
	key, stage string
	lang       locale.Locale
	window     *deliverywindow.Window
	now        time.Time
	look       *mcDomain.EmailLook
}

// windowRun sends built-in key for one stage of a parcel with window, to
// a customer reading lang, at now; the email's HTML and the WhatsApp text.
func windowRun(t *testing.T, c windowCase) (string, string) {
	t.Helper()
	d, ok := mcDomain.DefaultTemplateFor(c.key, locale.English)
	require.True(t, ok)
	tpl := d.Template
	tpl.ID = "template-1"
	rule := d.Rule
	rule.ID, rule.TemplateID = "rule-1", "template-1"
	email, evo := &fakeEmailClient{}, &fakeEvolutionAPIClient{}
	customer := withPhone(customersDomain.TrackingBoth)
	customer.ID, customer.FirstName, customer.Email, customer.Invoicing = "cust-1", "Ana", "ana@example.com", customersDomain.Invoicing{Language: string(c.lang)}
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo:     &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"template-1": tpl}},
		salesOrders:  &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {ID: "order-1", Number: "1042", CustomerID: strPtr("cust-1")}}},
		customers:    &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": customer}},
		conns:        &fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		shipments: map[string][]shippingDomain.Shipment{"order-1": {
			{ID: "s-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SABC0001", TrackingURL: "https://track.example/3SABC0001", Status: 5, DeliveryWindow: c.window},
		}},
		origin:    integrationsDomain.OriginInternal,
		evoClient: evo, emailClient: email, history: &recordedEmails{},
	}).WithClock(func() time.Time { return c.now })
	if c.look != nil {
		uc = uc.WithEmailLook(fixedLook{*c.look})
	}
	require.NoError(t, uc.Execute(context.Background(), mcDomain.TriggerShipmentStage, "evt-1", map[string]any{
		"entity_id": "s-1", "data": map[string]any{
			"sales_order_id": "order-1", "stage": c.stage, "status_code": float64(5), "status_main": "distribution", "message_key": "s-1:" + c.stage,
		}}))
	require.Len(t, email.sent, 1)
	return email.sent[0].HTMLBody, evo.sentBody
}

var expectedSentence = map[locale.Locale]struct{ today, otherDay string }{
	locale.English:    {"Expected between 17:15 and 19:45.", "Expected on Wednesday 15 July between 17:15 and 19:45."},
	locale.Portuguese: {"Previsão: entre 17:15 e 19:45.", "Previsão: quarta-feira, 15 de julho, entre 17:15 e 19:45."},
	locale.Dutch:      {"Verwacht tussen 17:15 en 19:45.", "Verwacht op woensdag 15 juli tussen 17:15 en 19:45."},
}

// #387: "Out for delivery" and "Order shipped" say when the parcel is
// expected, by email and WhatsApp, in each language, with the date when it
// is not today -- and leave no empty sentence or line when it is unknown.
func TestParcelMessage_tellsTheExpectedDeliveryTime(t *testing.T) {
	morning := time.Date(2026, 7, 15, 6, 0, 0, 0, time.UTC)
	dayBefore := time.Date(2026, 7, 14, 18, 0, 0, 0, time.UTC)
	for _, key := range []struct{ key, stage string }{
		{mcDomain.DefaultShipmentOutForDelivery, "out_for_delivery"}, {mcDomain.DefaultOrderShipped, "with_carrier"},
	} {
		for lang, want := range expectedSentence {
			name := key.key + "/" + string(lang)
			html, text := windowRun(t, windowCase{key: key.key, stage: key.stage, lang: lang, window: amsterdamWindow(t), now: morning})
			assert.Contains(t, html, want.today, name)
			assert.Contains(t, text, want.today, name)

			html, text = windowRun(t, windowCase{key: key.key, stage: key.stage, lang: lang, window: amsterdamWindow(t), now: dayBefore})
			assert.Contains(t, html, want.otherDay, name)
			assert.Contains(t, text, want.otherDay, name)

			html, text = windowRun(t, windowCase{key: key.key, stage: key.stage, lang: lang, now: morning})
			assertNoSentence(t, name+" unknown", html, text)

			ended := time.Date(2026, 7, 15, 18, 0, 0, 0, time.UTC)
			html, text = windowRun(t, windowCase{key: key.key, stage: key.stage, lang: lang, window: amsterdamWindow(t), now: ended})
			assertNoSentence(t, name+" ended", html, text)
		}
	}
}

func assertNoSentence(t *testing.T, name, html, text string) {
	t.Helper()
	for _, s := range []string{"Expected", "Previsão", "Verwacht", "17:15", "<strong></strong>"} {
		assert.NotContains(t, html, s, name)
		assert.NotContains(t, text, s, name)
	}
	assert.NotContains(t, text, "\n\n", name+": no empty line")
	assert.False(t, strings.HasSuffix(text, "\n"), name)
}

// Never in a delivered, problem or pickup message, even with a window.
func TestParcelMessage_noDeliveryTimeAfterTheRound(t *testing.T) {
	morning := time.Date(2026, 7, 15, 6, 0, 0, 0, time.UTC)
	for _, key := range []struct{ key, stage string }{
		{mcDomain.DefaultShipmentDelivered, "delivered"}, {mcDomain.DefaultShipmentProblem, "problem"}, {mcDomain.DefaultShipmentPickupReady, "pickup_ready"},
	} {
		html, text := windowRun(t, windowCase{key: key.key, stage: key.stage, lang: locale.English, window: amsterdamWindow(t), now: morning})
		assertNoSentence(t, key.key, html, text)
	}
}
