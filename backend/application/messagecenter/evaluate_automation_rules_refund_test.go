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
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

const refundIssued = "payments.refund.issued"

type fixedDocuments struct {
	docs  mcDomain.MessageDocuments
	asked int
}

func (f *fixedDocuments) Documents(context.Context, map[string]any) (mcDomain.MessageDocuments, error) {
	f.asked++
	return f.docs, nil
}

type toldAlready bool

func (t toldAlready) Suppressed(context.Context, map[string]any) (bool, error) { return bool(t), nil }

type refundEngine struct {
	uc      *appmc.EvaluateAutomationRulesUseCase
	email   *fakeEmailClient
	history *recordedEmails
}

// newRefundEngine is the built-in "Refund issued" message (English) for
// order-1 of origin, its customer's email address email; runs is how many
// events it is given (1 by default).
func newRefundEngine(t *testing.T, origin integrationsDomain.Origin, email string, runs ...int) *refundEngine {
	t.Helper()
	d, ok := mcDomain.DefaultTemplateFor(mcDomain.DefaultRefundIssued, locale.English)
	require.True(t, ok)
	tpl := d.Template
	tpl.ID = "template-1"
	rule := d.Rule
	rule.ID, rule.TemplateID = "rule-1", "template-1"
	e := &refundEngine{email: &fakeEmailClient{}, history: &recordedEmails{}}
	e.uc = newEvalUseCase(t, evalDeps{
		ruleRepo:     &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"template-1": tpl}},
		salesOrders: &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {
			ID: "order-1", Number: "1042", CustomerID: strPtr("cust-1"), CurrencyCode: "EUR", TotalMinorUnits: 3270}}},
		customers: &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", FirstName: "Ana", Email: email}}},
		conns:     &fakeConnectionRepo{},
		origin:    origin, emailClient: e.email, history: e.history, txs: append(runs, 1)[0],
	})
	return e
}

func refundEvent(refundID string, amount, refunded, remaining int64, full bool) map[string]any {
	return map[string]any{
		"sales_order_id": "order-1", "refund_id": refundID, "line_item_id": "li-1", "item_name": "Pão de queijo 400g",
		"quantity": float64(1), "amount_minor_units": float64(amount), "currency_code": "EUR",
		"refunded_total_minor_units": float64(refunded), "remaining_minor_units": float64(remaining), "full": full,
	}
}

func (e *refundEngine) run(t *testing.T, eventID string, payload map[string]any) {
	t.Helper()
	require.NoError(t, e.uc.Execute(context.Background(), refundIssued, eventID, payload))
}

// #342: a partial refund names the item, the amount and what is left.
func TestRefundMessage_partial(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "ana@example.com")
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))

	require.Len(t, e.email.sent, 1)
	body := e.email.sent[0].HTMLBody
	assert.Contains(t, body, "1 × Pão de queijo 400g")
	assert.Contains(t, body, "€4.99")
	assert.Contains(t, body, "Left of your order")
	assert.Contains(t, body, "€27.71")
	assert.NotContains(t, body, "refunded in full")
	assert.NotContains(t, body, "credit note", "no credit note issued")
	require.Len(t, e.history.got, 1, "kept in the sent-message history")
	assert.Equal(t, "order-1", e.history.got[0].SalesOrderID)
}

// A full refund says the order is refunded in full, with nothing left.
func TestRefundMessage_full(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "ana@example.com")
	e.run(t, "evt-1", refundEvent("r-1", 3270, 3270, 0, true))

	require.Len(t, e.email.sent, 1)
	body := e.email.sent[0].HTMLBody
	assert.Contains(t, body, "refunded in full")
	assert.NotContains(t, body, "Left of your order")
}

// Two partial refunds of one order are two messages; one refund told
// again -- the event delivered twice, or raised again -- is one.
func TestRefundMessage_oncePerRefund(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "ana@example.com", 4)
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))
	e.run(t, "evt-2", refundEvent("r-1", 499, 499, 2771, false))
	e.run(t, "evt-3", refundEvent("r-2", 600, 1099, 2171, false))

	require.Len(t, e.email.sent, 2)
	assert.Contains(t, e.email.sent[1].HTMLBody, "€21.71", "the second names what is left after both")
}

// The issued credit note goes with the email; its number is in the words.
func TestRefundMessage_withTheCreditNote(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "ana@example.com")
	pdf := messaging.Attachment{Filename: "CN-2026-0007.pdf", ContentType: "application/pdf", Data: []byte("%PDF")}
	docs := &fixedDocuments{docs: mcDomain.MessageDocuments{Data: map[string]any{"credit_note_number": "CN-2026-0007"}, Attachments: []messaging.Attachment{pdf}}}
	e.uc.WithDocuments(refundIssued, docs)
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))

	require.Len(t, e.email.sent, 1)
	assert.Equal(t, []messaging.Attachment{pdf}, e.email.sent[0].Attachments)
	assert.Contains(t, e.email.sent[0].HTMLBody, "CN-2026-0007")
	assert.Equal(t, 1, docs.asked)
}

// A refund packing told the customer about gets no second message.
func TestRefundMessage_toldInPacking(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "ana@example.com")
	e.uc.WithSuppressor(refundIssued, toldAlready(true))
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))

	assert.Empty(t, e.email.sent)
	require.Len(t, e.history.got, 1)
	assert.Equal(t, mcDomain.SkipToldAlready, e.history.got[0].Reason)
}

// An order without an email address sends nothing, and says why.
func TestRefundMessage_noEmailAddress(t *testing.T) {
	e := newRefundEngine(t, integrationsDomain.OriginInternal, "")
	e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))

	assert.Empty(t, e.email.sent)
	require.Len(t, e.history.got, 1)
	assert.Equal(t, mcDomain.SkipNoRecipient, e.history.got[0].Reason)
}

// WooCommerce orders get it once the shop switches refunds on; Bol never.
func TestRefundMessage_wooCommerceOnlyWhenSwitchedOn(t *testing.T) {
	run := func(origin integrationsDomain.Origin, s *mcDomain.TrackingSettings) int {
		e := newRefundEngine(t, origin, "ana@example.com")
		if s != nil {
			e.uc.WithTrackingSettings(fixedTracking{*s})
		}
		e.run(t, "evt-1", refundEvent("r-1", 499, 499, 2771, false))
		return len(e.email.sent)
	}
	assert.Equal(t, 0, run(integrationsDomain.OriginWooCommerce, nil), "off unless switched on")
	assert.Equal(t, 0, run(integrationsDomain.OriginWooCommerce, &mcDomain.TrackingSettings{WooCommerce: true}), "the parcel switch is not the refunds'")
	assert.Equal(t, 1, run(integrationsDomain.OriginWooCommerce, &mcDomain.TrackingSettings{WooCommerceRefunds: true}))
	assert.Equal(t, 0, run(integrationsDomain.OriginBol, &mcDomain.TrackingSettings{WooCommerceRefunds: true}))
}
