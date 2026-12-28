package messagecenter_test

import (
	"context"
	"errors"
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

const statusChanged = "oms.sales_order.status_changed"

func historyDeps(template mcDomain.MessageTemplate, customerEmail string, history *recordedEmails, email *fakeEmailClient) evalDeps {
	rule := mcDomain.AutomationRule{ID: "rule-1", TriggerSubject: statusChanged, TemplateID: "template-1", Enabled: true}
	return evalDeps{
		ruleRepo:     &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"template-1": template}},
		salesOrders:  &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {ID: "order-1", CustomerID: strPtr("cust-1")}}},
		customers:    &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", FirstName: "Jane", Email: customerEmail}}},
		conns:        &fakeConnectionRepo{},
		emailClient:  email,
		history:      history,
	}
}

func historyTemplate(enabled bool) mcDomain.MessageTemplate {
	return mcDomain.MessageTemplate{ID: "template-1", Channels: []messaging.Channel{messaging.ChannelEmail}, Enabled: enabled,
		Subject: "Order update", Body: "<p>Hi {{customer_name}}</p>"}
}

func TestEvaluateAutomationRules_historyRecordsASentEmail(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	uc := newEvalUseCase(t, historyDeps(historyTemplate(true), "jane@example.com", history, email))

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	require.Len(t, history.got, 1)
	got := history.got[0]
	assert.NotEmpty(t, got.DedupeKey, "keyed by the event, so a redelivery does not send it again")
	got.DedupeKey = ""
	assert.NotEmpty(t, got.MessageID, "saved with its own Message-ID")
	assert.Equal(t, got.MessageID, email.sent[0].MessageID, "the one it went out with")
	got.MessageID = ""
	assert.Equal(t, mcDomain.SentEmail{
		Source: mcDomain.SentEmailSourceAutomation, Channel: messaging.ChannelEmail, Recipient: "jane@example.com", Subject: "Order update",
		HTMLBody: "<p>Hi Jane</p>", Status: mcDomain.SentEmailSent, RuleID: "rule-1", TemplateID: "template-1", TriggerSubject: statusChanged,
		SalesOrderID: "order-1", CustomerID: "cust-1", Language: locale.English,
	}, got)
}

// senderEmailClient is the platform email client sending as an address.
type senderEmailClient struct {
	fakeEmailClient
	from string
}

func (c *senderEmailClient) SenderAddress(context.Context) (string, error) { return c.from, nil }

func TestEvaluateAutomationRules_theCustomersEmailAsksForAReadReceipt(t *testing.T) {
	history := &recordedEmails{}
	email := &senderEmailClient{from: "Shop <hello@shop.example.com>"}
	d := historyDeps(historyTemplate(true), "jane@example.com", history, nil)
	d.fallback = email
	d.ruleRepo.bySubject[0].ExtraRecipients = []string{"staff@shop.example.com"}
	d.receipts = &stubReceiptSettings{current: mcDomain.DefaultReadReceiptSettings()}
	uc := newEvalUseCase(t, d)

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	require.Len(t, email.sent, 2)
	assert.Equal(t, "jane@example.com", email.sent[0].To)
	assert.Equal(t, "hello@shop.example.com", email.sent[0].ReceiptTo, "the customer is asked")
	assert.Contains(t, email.sent[0].MessageID, "@shop.example.com>")
	assert.Equal(t, "staff@shop.example.com", email.sent[1].To)
	assert.Empty(t, email.sent[1].ReceiptTo, "a rule's extra recipient is not")
	assert.NotEqual(t, email.sent[0].MessageID, email.sent[1].MessageID, "each email its own Message-ID")
}

func TestEvaluateAutomationRules_noReadReceiptWhenTheShopSwitchedThemOff(t *testing.T) {
	email := &senderEmailClient{from: "hello@shop.example.com"}
	d := historyDeps(historyTemplate(true), "jane@example.com", &recordedEmails{}, nil)
	d.fallback = email
	d.receipts = &stubReceiptSettings{current: mcDomain.ReadReceiptSettings{Ask: false}}
	uc := newEvalUseCase(t, d)

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	require.Len(t, email.sent, 1)
	assert.Empty(t, email.sent[0].ReceiptTo)
	assert.NotEmpty(t, email.sent[0].MessageID)
}

func TestEvaluateAutomationRules_aFailedEmailIsKeptAsFailedAndTriedAgainOnRedelivery(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{err: errors.New("smtp: 535 auth failed")}
	d := historyDeps(historyTemplate(true), "jane@example.com", history, email)
	d.txs = 2
	uc := newEvalUseCase(t, d)
	payload := map[string]any{"sales_order_id": "order-1"}

	err := uc.Execute(tenantCtx(), statusChanged, "evt-1", payload)

	require.Error(t, err, "redelivered: it did not go")
	require.Len(t, history.got, 1)
	assert.Equal(t, mcDomain.SentEmailFailed, history.got[0].Status)
	assert.Equal(t, "smtp: 535 auth failed", history.got[0].Reason)

	email.err = nil
	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", payload))
	require.Len(t, history.got, 1, "the same message")
	assert.Equal(t, mcDomain.SentEmailSent, history.got[0].Status)
	assert.Len(t, email.sent, 1, "went on the second try")
}

func TestEvaluateAutomationRules_anEmailThatCannotBeSavedIsNotSentAndTheEventIsRetried(t *testing.T) {
	history, email := &recordedEmails{err: errors.New("db down")}, &fakeEmailClient{}
	uc := newEvalUseCase(t, historyDeps(historyTemplate(true), "jane@example.com", history, email))

	err := uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"})

	require.ErrorIs(t, err, appmc.ErrMessageNotSaved, "redelivered to try again")
	assert.Empty(t, email.sent, "not saved, not sent")
}

func TestEvaluateAutomationRules_aRedeliveredEventSendsNothingTwice(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	d := historyDeps(historyTemplate(true), "jane@example.com", history, email)
	d.txs = 3
	uc := newEvalUseCase(t, d)
	payload := map[string]any{"sales_order_id": "order-1"}

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", payload))
	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", payload))
	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-2", payload))

	assert.Len(t, email.sent, 2, "once per event")
}

func TestEvaluateAutomationRules_historyRecordsASkipWithNobodyToSendTo(t *testing.T) {
	history, email := &recordedEmails{}, &fakeEmailClient{}
	uc := newEvalUseCase(t, historyDeps(historyTemplate(true), "", history, email))

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	assert.Empty(t, email.sent)
	require.Len(t, history.got, 1)
	assert.Equal(t, mcDomain.SentEmail{
		Source: mcDomain.SentEmailSourceAutomation, Channel: messaging.ChannelEmail, Subject: "Order update", Status: mcDomain.SentEmailSkipped,
		Reason: mcDomain.SkipNoRecipient, RuleID: "rule-1", TemplateID: "template-1", TriggerSubject: statusChanged,
		SalesOrderID: "order-1", CustomerID: "cust-1", DedupeKey: "automation-skip:evt-1:rule-1", Language: locale.English,
	}, history.got[0])
}

func TestEvaluateAutomationRules_historyRecordsASkipForADisabledTemplate(t *testing.T) {
	history := &recordedEmails{}
	uc := newEvalUseCase(t, historyDeps(historyTemplate(false), "jane@example.com", history, &fakeEmailClient{}))

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	require.Len(t, history.got, 1)
	assert.Equal(t, mcDomain.SentEmailSkipped, history.got[0].Status)
	assert.Equal(t, mcDomain.SkipTemplateDisabled, history.got[0].Reason)
}

func TestEvaluateAutomationRules_whatsAppIsSavedBeforeItGoes(t *testing.T) {
	history, evo := &recordedEmails{}, &fakeEvolutionAPIClient{}
	template := mcDomain.MessageTemplate{ID: "template-1", Channels: []messaging.Channel{messaging.ChannelWhatsApp}, Enabled: true, TextBody: "Hi <{{customer_name}}>"}
	d := historyDeps(template, "jane@example.com", history, &fakeEmailClient{})
	d.customers = &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone}}}
	d.conns = &fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}}
	d.evoClient = evo
	uc := newEvalUseCase(t, d)

	require.NoError(t, uc.Execute(tenantCtx(), statusChanged, "evt-1", map[string]any{"sales_order_id": "order-1"}))

	assert.Equal(t, "Hi <Jane>", evo.sentBody)
	require.Len(t, history.got, 1)
	got := history.got[0]
	assert.Equal(t, messaging.ChannelWhatsApp, got.Channel)
	assert.Equal(t, "31612345678", got.Recipient)
	assert.Equal(t, mcDomain.TextBody("Hi <Jane>"), got.HTMLBody, "the exact text, kept readable")
	assert.Equal(t, mcDomain.SentEmailSent, got.Status)
	assert.Equal(t, "rule-1", got.RuleID)
	assert.Equal(t, "order-1", got.SalesOrderID)
	assert.Equal(t, "cust-1", got.CustomerID)
}
