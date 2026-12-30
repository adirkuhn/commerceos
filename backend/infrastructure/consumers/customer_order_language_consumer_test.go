package consumers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type languageFill struct{ tenant, customer, order, language string }

type stubOrderLanguage struct {
	fills []languageFill
	err   error
}

func (s *stubOrderLanguage) FromOrder(ctx context.Context, customerID, orderID, language string) error {
	s.fills = append(s.fills, languageFill{tenant.IDFromContext(ctx), customerID, orderID, language})
	return s.err
}

func orderEventMsg(t *testing.T, subject, eventID, orderID string, data map[string]any) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{Base: events.Base{EventID: eventID, OccurredAt: time.Now()}, TenantID: "tenant-1", EntityID: orderID, Data: data})
	require.NoError(t, err)
	return &nats.Msg{Subject: subject, Data: payload}
}

// An order made here or imported from a channel hands its language and
// customer to customers, once per event.
func TestCustomerOrderLanguageConsumers_passTheOrdersLanguageOnce(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	fill := &stubOrderLanguage{}
	created := consumers.NewCustomerLanguageSalesOrderCreatedConsumer(processed, fill, &stubDLQPublisher{})
	imported := consumers.NewCustomerLanguageOrderImportedConsumer(processed, fill, &stubDLQPublisher{})

	created.Handle(orderEventMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1", map[string]any{"customer_id": "c-1", "language": "nl"}))
	imported.Handle(orderEventMsg(t, events.ChannelOrderImported.Subject, "evt-2", "so-2", map[string]any{"customer_id": "c-2", "language": "pt-BR"}))
	processed.processed[key("evt-1", consumers.CustomerLanguageSalesOrderCreatedConsumerName)] = true
	created.Handle(orderEventMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1", map[string]any{"customer_id": "c-1", "language": "nl"}))

	assert.Equal(t, []languageFill{{"tenant-1", "c-1", "so-1", "nl"}, {"tenant-1", "c-2", "so-2", "pt-BR"}}, fill.fills)
	assert.Equal(t, []string{"evt-1|" + consumers.CustomerLanguageSalesOrderCreatedConsumerName,
		"evt-2|" + consumers.CustomerLanguageOrderImportedConsumerName}, processed.marked)
}

// #386: the customer chose another language for an order in the shop
// later; that hands it on the same way.
func TestCustomerOrderLanguageConsumer_passesALanguageChosenLater(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	fill := &stubOrderLanguage{}
	changed := consumers.NewCustomerLanguageOrderLanguageChangedConsumer(processed, fill, &stubDLQPublisher{})

	changed.Handle(orderEventMsg(t, events.SalesOrderLanguageChanged.Subject, "evt-3", "so-3", map[string]any{"customer_id": "c-3", "language": "nl"}))

	assert.Equal(t, consumers.CustomerLanguageOrderLanguageChangedConsumerName, changed.Name())
	assert.Equal(t, []languageFill{{"tenant-1", "c-3", "so-3", "nl"}}, fill.fills)
	assert.Equal(t, []string{"evt-3|" + consumers.CustomerLanguageOrderLanguageChangedConsumerName}, processed.marked)
}

// A guest order (customer_id null) or one from before orders kept their
// language (no language key) is passed on as nothing to fill.
func TestCustomerOrderLanguageConsumer_guestOrUnknownIsPassedAsEmpty(t *testing.T) {
	fill := &stubOrderLanguage{}
	c := consumers.NewCustomerLanguageSalesOrderCreatedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, fill, &stubDLQPublisher{})

	c.Handle(orderEventMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1", map[string]any{"customer_id": nil, "language": "nl"}))
	c.Handle(orderEventMsg(t, events.SalesOrderCreated.Subject, "evt-2", "so-2", map[string]any{"customer_id": "c-1"}))

	assert.Equal(t, []languageFill{{"tenant-1", "", "so-1", "nl"}, {"tenant-1", "c-1", "so-2", ""}}, fill.fills)
}

func TestCustomerOrderLanguageConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewCustomerLanguageSalesOrderCreatedConsumer(processed, &stubOrderLanguage{err: errors.New("db down")}, &stubDLQPublisher{})

	c.Handle(orderEventMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1", map[string]any{"customer_id": "c-1", "language": "nl"}))

	assert.Empty(t, processed.marked)
}

func TestCustomerOrderLanguageConsumer_dropsABadPayload(t *testing.T) {
	fill := &stubOrderLanguage{}
	c := consumers.NewCustomerLanguageOrderImportedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, fill, &stubDLQPublisher{})

	c.Handle(&nats.Msg{Data: []byte("{")})

	assert.Empty(t, fill.fills)
}

type stubRememberLanguage struct {
	got []languageFill
	err error
}

func (s *stubRememberLanguage) RememberFromMessage(ctx context.Context, customerID, orderID, language string) error {
	s.got = append(s.got, languageFill{tenant.IDFromContext(ctx), customerID, orderID, language})
	return s.err
}

// The packing message's language becomes the customer's only when staff
// asked to remember it, once per event.
func TestCustomerMessageLanguageConsumer_remembersOnlyWhenAsked(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	remember := &stubRememberLanguage{}
	c := consumers.NewCustomerMessageLanguageConsumer(processed, remember, &stubDLQPublisher{})
	subject := events.SalesOrderItemsChanged.Subject

	c.Handle(orderEventMsg(t, subject, "evt-1", "so-1", map[string]any{"message_language": "nl"}))
	c.Handle(orderEventMsg(t, subject, "evt-2", "so-1", map[string]any{"message_language": "nl", "remember_language": true, "customer_id": "c-1"}))
	processed.processed[key("evt-2", consumers.CustomerLanguageItemsChangedConsumerName)] = true
	c.Handle(orderEventMsg(t, subject, "evt-2", "so-1", map[string]any{"message_language": "nl", "remember_language": true, "customer_id": "c-1"}))

	assert.Equal(t, []languageFill{{"tenant-1", "c-1", "so-1", "nl"}}, remember.got)
	assert.Equal(t, []string{"evt-2|" + consumers.CustomerLanguageItemsChangedConsumerName}, processed.marked)
}

func TestCustomerMessageLanguageConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewCustomerMessageLanguageConsumer(processed, &stubRememberLanguage{err: errors.New("db down")}, &stubDLQPublisher{})

	c.Handle(orderEventMsg(t, events.SalesOrderItemsChanged.Subject, "evt-1", "so-1", map[string]any{"message_language": "nl", "remember_language": true, "customer_id": "c-1"}))

	assert.Empty(t, processed.marked)
}
