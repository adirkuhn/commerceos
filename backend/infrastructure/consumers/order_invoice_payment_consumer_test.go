package consumers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubInvoicePaymentSync struct {
	recorded, deleted []string
	balances          []int64
	tenants           []string
	err               error
}

func (s *stubInvoicePaymentSync) PaymentRecorded(ctx context.Context, invoiceID string, balance int64) error {
	s.recorded = append(s.recorded, invoiceID)
	s.balances = append(s.balances, balance)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func (s *stubInvoicePaymentSync) PaymentDeleted(ctx context.Context, invoiceID string, balance int64) error {
	s.deleted = append(s.deleted, invoiceID)
	s.balances = append(s.balances, balance)
	return s.err
}

func invoicePaymentMsg(t *testing.T, eventID string, data map[string]any) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{Base: events.Base{EventID: eventID}, TenantID: "tenant-1", EntityID: "pay-1", Data: data})
	require.NoError(t, err)
	return &nats.Msg{Data: payload}
}

func TestOrderInvoicePaymentConsumers_passTheInvoiceAndBalanceOnce(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{"evt-0|" + consumers.OrderInvoicePaymentRecordedConsumerName: true}}
	sync := &stubInvoicePaymentSync{}
	recorded := consumers.NewOrderInvoicePaymentRecordedConsumer(processed, sync, &stubDLQPublisher{})
	deleted := consumers.NewOrderInvoicePaymentDeletedConsumer(processed, sync, &stubDLQPublisher{})

	recorded.Handle(invoicePaymentMsg(t, "evt-0", map[string]any{"invoice_id": "inv-0", "balance_minor_units": 0}))
	recorded.Handle(invoicePaymentMsg(t, "evt-1", map[string]any{"invoice_id": "inv-1", "balance_minor_units": 0}))
	deleted.Handle(invoicePaymentMsg(t, "evt-2", map[string]any{"invoice_id": "inv-1", "balance_minor_units": 1210}))

	assert.Equal(t, []string{"inv-1"}, sync.recorded, "an event handled before is skipped")
	assert.Equal(t, []string{"inv-1"}, sync.deleted)
	assert.Equal(t, []int64{0, 1210}, sync.balances)
	assert.Equal(t, []string{"tenant-1"}, sync.tenants)
	assert.Equal(t, []string{"evt-1|" + consumers.OrderInvoicePaymentRecordedConsumerName,
		"evt-2|" + consumers.OrderInvoicePaymentDeletedConsumerName}, processed.marked)
}

func TestOrderInvoicePaymentConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewOrderInvoicePaymentRecordedConsumer(processed, &stubInvoicePaymentSync{err: errors.New("db down")}, &stubDLQPublisher{})

	c.Handle(invoicePaymentMsg(t, "evt-1", map[string]any{"invoice_id": "inv-1", "balance_minor_units": 0}))

	assert.Empty(t, processed.marked)
}

func TestOrderInvoicePaymentConsumer_dropsABadPayload(t *testing.T) {
	sync := &stubInvoicePaymentSync{}
	c := consumers.NewOrderInvoicePaymentRecordedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, sync, &stubDLQPublisher{})

	c.Handle(&nats.Msg{Data: []byte("{")})
	c.Handle(invoicePaymentMsg(t, "evt-1", map[string]any{"invoice_id": "inv-1"}))

	assert.Empty(t, sync.recorded)
}
