package messagecenter_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// builtInItemsChanged is the three built-in packing changes rules with
// their templates, as a shop gets them.
func builtInItemsChanged(t *testing.T, lang locale.Locale) (*stubAutomationRuleRepo, *stubMessageTemplateRepo) {
	t.Helper()
	rules, templates := &stubAutomationRuleRepo{}, &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{}}
	for _, key := range []string{mcDomain.DefaultItemRefunded, mcDomain.DefaultItemReplaced, mcDomain.DefaultItemsRefundedReplaced} {
		d, ok := mcDomain.DefaultTemplateFor(key, lang)
		require.True(t, ok)
		tmpl, rule := d.Template, d.Rule
		tmpl.ID, rule.ID, rule.TemplateID = "tmpl-"+key, "rule-"+key, "tmpl-"+key
		templates.byID[tmpl.ID] = tmpl
		rules.bySubject = append(rules.bySubject, rule)
	}
	return rules, templates
}

// itemsChangedPayload is the event as the consumer receives it: an
// EntityAction, through JSON.
func itemsChangedPayload(t *testing.T, kind, key string) map[string]any {
	t.Helper()
	data := map[string]any{
		"sales_order_id": "order-1", "packing_session_id": "session-1", "message_key": key, "change_kind": kind, "currency_code": "EUR",
		"refunded_items":           []map[string]any{{"name": "Jam <b>x</b>", "quantity": 1, "amount_minor_units": 499, "reason": "no stock"}},
		"replaced_items":           []map[string]any{{"original_name": "Tea", "original_quantity": 2, "new_name": "Green tea", "new_quantity": 2}},
		"extra_items":              []map[string]any{},
		"refund_total_minor_units": 499, "staff_note": "Sorry & thanks",
	}
	raw, err := json.Marshal(map[string]any{"event": mcDomain.TriggerItemsChanged, "entity_id": "order-1", "data": data})
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(raw, &payload))
	return payload
}

func itemsChangedDeps(t *testing.T, origin integrationsDomain.Origin, history *recordedEmails, email *fakeEmailClient) evalDeps {
	rules, templates := builtInItemsChanged(t, locale.English)
	return evalDeps{
		ruleRepo: rules, templateRepo: templates, origin: origin,
		salesOrders: &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": orderFixture()}},
		customers:   &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", FirstName: "Ana", Email: "ana@x.nl"}}},
		conns:       &fakeConnectionRepo{}, emailClient: email, history: history, txs: 3,
	}
}

func TestEvaluateAutomationRules_itemsChangedSendsTheMessageOfItsKindAlsoForWooCommerce(t *testing.T) {
	email := &fakeEmailClient{}
	uc := newEvalUseCase(t, itemsChangedDeps(t, integrationsDomain.OriginWooCommerce, &recordedEmails{}, email))

	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-1", itemsChangedPayload(t, mcDomain.ChangeKindBoth, "session-1")))

	require.Len(t, email.sent, 1, "one message for every change of the order, WooCommerce included")
	msg := email.sent[0]
	assert.Equal(t, "ana@x.nl", msg.To)
	assert.Equal(t, "Order #1001: changes to your order", msg.Subject)
	assert.Contains(t, msg.HTMLBody, "Jam &lt;b&gt;x&lt;/b&gt;", "names are escaped")
	assert.Contains(t, msg.HTMLBody, "Sorry &amp; thanks")
	assert.Contains(t, msg.HTMLBody, "Green tea")
	assert.Contains(t, msg.HTMLBody, "will refund €4.99")
	assert.NotContains(t, msg.HTMLBody, "no stock", "the reason is internal")
	assert.NotContains(t, strings.ToLower(msg.HTMLBody), "we refunded")
	assert.Equal(t, 1, strings.Count(msg.HTMLBody, "Jam &lt;b&gt;x&lt;/b&gt;"))
}

func TestEvaluateAutomationRules_itemsChangedTwiceForOneSessionSendsOnce(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	uc := newEvalUseCase(t, itemsChangedDeps(t, "", history, email))

	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-1", itemsChangedPayload(t, mcDomain.ChangeKindRefund, "session-1")))
	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-1", itemsChangedPayload(t, mcDomain.ChangeKindRefund, "session-1")),
		"the same event delivered again")
	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-2", itemsChangedPayload(t, mcDomain.ChangeKindRefund, "session-1")),
		"the same session's message asked for again")

	assert.Len(t, email.sent, 1)
	assert.Len(t, history.got, 1)
	assert.Equal(t, "Order #1001: an item is not available", email.sent[0].Subject)
}

func TestEvaluateAutomationRules_itemsChangedSendAgainIsANewMessage(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	uc := newEvalUseCase(t, itemsChangedDeps(t, "", history, email))

	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-1", itemsChangedPayload(t, mcDomain.ChangeKindReplacement, "session-1")))
	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerItemsChanged, "evt-2", itemsChangedPayload(t, mcDomain.ChangeKindReplacement, "session-1:again:evt-2")))

	assert.Len(t, email.sent, 2)
}

type fixedSuppressor struct {
	told bool
	got  map[string]any
}

func (f *fixedSuppressor) Suppressed(_ context.Context, payload map[string]any) (bool, error) {
	f.got = payload
	return f.told, nil
}

func refundReviewDeps(t *testing.T, history *recordedEmails, email *fakeEmailClient) evalDeps {
	d, _ := mcDomain.DefaultTemplateFor(mcDomain.DefaultRefundReview, locale.English)
	tmpl, rule := d.Template, d.Rule
	tmpl.ID, rule.ID, rule.TemplateID = "tmpl-review", "rule-review", "tmpl-review"
	return evalDeps{
		ruleRepo: &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}}, templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{tmpl.ID: tmpl}},
		salesOrders: &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": orderFixture()}},
		customers:   &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", Email: "ana@x.nl"}}},
		conns:       &fakeConnectionRepo{}, emailClient: email, history: history,
	}
}

func TestEvaluateAutomationRules_refundUnderReviewIsNotSentWhenPackingToldTheCustomer(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	told := &fixedSuppressor{told: true}
	uc := newEvalUseCase(t, refundReviewDeps(t, history, email)).WithSuppressor("payments.refund.manual_review_required", told)
	payload := map[string]any{"sales_order_id": "order-1", "line_item_id": "li-1", "amount_minor_units": float64(499)}

	require.NoError(t, uc.Execute(tenantCtx(), "payments.refund.manual_review_required", "evt-1", payload))

	assert.Empty(t, email.sent, "the packing changes message told them already")
	require.Len(t, history.got, 1)
	assert.Equal(t, mcDomain.SentEmailSkipped, history.got[0].Status)
	assert.Equal(t, mcDomain.SkipToldAlready, history.got[0].Reason)
	assert.Equal(t, "li-1", told.got["line_item_id"])
}

func TestEvaluateAutomationRules_refundUnderReviewStillGoesForOtherRefunds(t *testing.T) {
	email := &fakeEmailClient{}
	uc := newEvalUseCase(t, refundReviewDeps(t, &recordedEmails{}, email)).WithSuppressor("payments.refund.manual_review_required", &fixedSuppressor{})

	require.NoError(t, uc.Execute(tenantCtx(), "payments.refund.manual_review_required", "evt-1",
		map[string]any{"sales_order_id": "order-1", "line_item_id": "li-9", "amount_minor_units": float64(499)}))

	assert.Len(t, email.sent, 1)
}
