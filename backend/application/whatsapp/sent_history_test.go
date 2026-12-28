package whatsapp_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// keptMessages is the sent-message history: saved before sending (err:
// not saved, not sent), a key that did not fail sent once.
type keptMessages struct {
	kept []mcDomain.SentEmail
	err  error
}

func (h *keptMessages) Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error {
	if h.err != nil {
		return fmt.Errorf("not saved: %w", h.err)
	}
	for _, k := range h.kept {
		if e.DedupeKey != "" && k.DedupeKey == e.DedupeKey && k.Status != mcDomain.SentEmailFailed {
			return mcDomain.ErrSentEmailDuplicate
		}
	}
	err := send(ctx)
	e.Status = mcDomain.SentEmailSent
	if err != nil {
		e.Status = mcDomain.SentEmailFailed
	}
	h.kept = append(h.kept, e)
	return err
}

func orderStatusUC(t *testing.T, txs int, client *fakeEvolutionAPIClient, history *keptMessages) *appwhatsapp.NotifyOrderStatusUseCase {
	return appwhatsapp.NewNotifyOrderStatusUseCase(
		newMockGormDB(t, txs),
		&fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{
			"order-1": {ID: "order-1", Number: "1001", Status: omsDomain.SalesOrderStatusShipped, CustomerID: strPtr("cust-1")},
		}},
		&fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone}}},
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
	).WithHistory(history)
}

func TestNotifyOrderStatus_isSavedBeforeItGoes(t *testing.T) {
	client, history := &fakeEvolutionAPIClient{}, &keptMessages{}

	require.NoError(t, orderStatusUC(t, 1, client, history).Execute(context.Background(), "order-1", "evt-1"))

	require.Len(t, history.kept, 1)
	k := history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourceOrderUpdate, k.Source)
	assert.Equal(t, messaging.ChannelWhatsApp, k.Channel)
	assert.Equal(t, "31612345678", k.Recipient)
	assert.Equal(t, mcDomain.TextBody(client.sentBody), k.HTMLBody, "the exact text")
	assert.Equal(t, "order-1", k.SalesOrderID)
	assert.Equal(t, "cust-1", k.CustomerID)
	assert.Equal(t, "order_status:evt-1", k.DedupeKey)
}

func TestNotifyOrderStatus_notSavedIsNotSent(t *testing.T) {
	client := &fakeEvolutionAPIClient{}

	err := orderStatusUC(t, 1, client, &keptMessages{err: errors.New("db down")}).Execute(context.Background(), "order-1", "evt-1")

	assert.Error(t, err, "redelivered to try again")
	assert.Empty(t, client.sentTo)
}

func TestNotifyOrderStatus_aRedeliveredEventSendsNothingTwice(t *testing.T) {
	history := &keptMessages{}
	uc := orderStatusUC(t, 2, &fakeEvolutionAPIClient{}, history)
	require.NoError(t, uc.Execute(context.Background(), "order-1", "evt-1"))

	again := &fakeEvolutionAPIClient{}
	require.NoError(t, orderStatusUC(t, 1, again, history).Execute(context.Background(), "order-1", "evt-1"))

	assert.Empty(t, again.sentTo)
	assert.Len(t, history.kept, 1)
}

func TestNotifyShipmentDelivery_isSavedOncePerDeliveryStatus(t *testing.T) {
	client, history := &fakeEvolutionAPIClient{}, &keptMessages{}
	uc := newDeliveryTestUseCase(t, client).WithHistory(history)

	require.NoError(t, uc.Execute(context.Background(), "order-1", 7))

	require.Len(t, history.kept, 1)
	k := history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourceOrderUpdate, k.Source)
	assert.Equal(t, messaging.ChannelWhatsApp, k.Channel)
	assert.Equal(t, "order-1", k.SalesOrderID)
	assert.Equal(t, "cust-1", k.CustomerID)
	assert.Equal(t, "delivery:order-1:7", k.DedupeKey)

	again := &fakeEvolutionAPIClient{}
	require.NoError(t, newDeliveryTestUseCase(t, again).WithHistory(history).Execute(context.Background(), "order-1", 7))
	assert.Empty(t, again.sentTo, "the same delivery status reported again sends nothing")
}

func TestBotReply_isSavedBeforeItGoes(t *testing.T) {
	client, history := &fakeEvolutionAPIClient{}, &keptMessages{}
	uc := appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 2),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
		&fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123", StockQuantity: 7, CurrencyCode: "EUR"}},
		&fakeCustomerRepo{byPhone: map[string]customersDomain.Customer{"31612345678": {ID: "cust-1", FirstName: "Jane"}}},
		nil,
		&fakeMessageRepo{}, nil, nil, &eventrecordtest.Outbox{}).WithHistory(history)

	require.NoError(t, uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "STOCK ABC123", false)))

	require.Len(t, history.kept, 1)
	k := history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourceWhatsAppBot, k.Source)
	assert.Equal(t, messaging.ChannelWhatsApp, k.Channel)
	assert.Equal(t, "31612345678", k.Recipient)
	assert.Equal(t, mcDomain.TextBody(client.sentBody), k.HTMLBody)
	assert.Equal(t, "cust-1", k.CustomerID)
	assert.Equal(t, "whatsapp_bot:evt-1", k.DedupeKey)
}

func TestBotReply_notSavedIsNotSent(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 1),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
		&fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123"}},
		&fakeCustomerRepo{},
		nil,
		&fakeMessageRepo{}, nil, nil, &eventrecordtest.Outbox{}).WithHistory(&keptMessages{err: errors.New("db down")})

	assert.Error(t, uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "STOCK ABC123", false)))
	assert.Empty(t, client.sentTo)
}
