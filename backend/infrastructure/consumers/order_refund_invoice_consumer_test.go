package consumers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubRefundInvoicer struct {
	ids, tenants []string
	err          error
}

func (s *stubRefundInvoicer) RefundChanged(ctx context.Context, id string) error {
	s.ids = append(s.ids, id)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func TestOrderRefundInvoiceConsumer_bringsTheInvoiceUpToDateOncePerEvent(t *testing.T) {
	for _, c := range []struct {
		subject, name string
		make          func(*stubProcessedEvents, *stubRefundInvoicer) *consumers.OrderRefundInvoiceConsumer
	}{
		{events.SalesOrderRefundCreated.Subject, consumers.OrderRefundCreatedInvoiceConsumerName,
			func(p *stubProcessedEvents, s *stubRefundInvoicer) *consumers.OrderRefundInvoiceConsumer {
				return consumers.NewOrderRefundCreatedInvoiceConsumer(p, s, &stubDLQPublisher{})
			}},
		{events.SalesOrderRefundPaid.Subject, consumers.OrderRefundPaidInvoiceConsumerName,
			func(p *stubProcessedEvents, s *stubRefundInvoicer) *consumers.OrderRefundInvoiceConsumer {
				return consumers.NewOrderRefundPaidInvoiceConsumer(p, s, &stubDLQPublisher{})
			}},
	} {
		processed := &stubProcessedEvents{processed: map[string]bool{"evt-0|" + c.name: true}}
		invoicer := &stubRefundInvoicer{}
		consumer := c.make(processed, invoicer)

		consumer.Handle(entityActionMsg(t, c.subject, "evt-1", "r-1"))
		consumer.Handle(entityActionMsg(t, c.subject, "evt-0", "r-0"))

		assert.Equal(t, c.name, consumer.Name())
		assert.Equal(t, []string{"r-1"}, invoicer.ids, "a redelivery is not handled again")
		assert.Equal(t, []string{"tenant-1"}, invoicer.tenants)
		assert.Equal(t, []string{"evt-1|" + c.name}, processed.marked)
	}
}

func TestOrderRefundInvoiceConsumer_aFailureIsRetried(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewOrderRefundPaidInvoiceConsumer(processed, &stubRefundInvoicer{err: errors.New("db down")}, &stubDLQPublisher{})
	c.Handle(entityActionMsg(t, events.SalesOrderRefundPaid.Subject, "evt-1", "r-1"))
	assert.Empty(t, processed.marked)
}

func TestOrderRefundInvoiceConsumer_dropsABadPayload(t *testing.T) {
	invoicer := &stubRefundInvoicer{}
	c := consumers.NewOrderRefundCreatedInvoiceConsumer(&stubProcessedEvents{processed: map[string]bool{}}, invoicer, &stubDLQPublisher{})
	c.Handle(&nats.Msg{Data: []byte("{")})
	assert.Empty(t, invoicer.ids)
}

// creditingInvoicer makes a refund's credit note the first time only, as
// RefundChanged does (it finds the refund linked when run again).
type creditingInvoicer struct {
	credited map[string]int
	runs     int
}

func (c *creditingInvoicer) RefundChanged(_ context.Context, id string) error {
	c.runs++
	if c.credited[id] == 0 {
		c.credited[id]++
	}
	return nil
}

// A refund recorded after the invoice was issued (#295, PR 3): when the
// event could not be marked handled it comes again and is run again; the
// use case finds the refund credited and makes no second credit note.
// Marked once, a redelivery is not run at all.
func TestOrderRefundInvoiceConsumer_aReplayMakesNoSecondCreditNote(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}, markErr: errors.New("db blip")}
	invoicer := &creditingInvoicer{credited: map[string]int{}}
	c := consumers.NewOrderRefundCreatedInvoiceConsumer(processed, invoicer, &stubDLQPublisher{})

	c.Handle(entityActionMsg(t, events.SalesOrderRefundCreated.Subject, "evt-1", "r-1"))
	processed.markErr = nil
	c.Handle(entityActionMsg(t, events.SalesOrderRefundCreated.Subject, "evt-1", "r-1"))
	processed.processed[key("evt-1", c.Name())] = true
	c.Handle(entityActionMsg(t, events.SalesOrderRefundCreated.Subject, "evt-1", "r-1"))

	assert.Equal(t, 2, invoicer.runs, "run again once it was not marked, never after")
	assert.Equal(t, 1, invoicer.credited["r-1"])
	assert.Equal(t, []string{"evt-1|" + c.Name()}, processed.marked)
}
