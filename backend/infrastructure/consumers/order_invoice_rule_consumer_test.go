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

type stubRuleApplier struct {
	orders, tenants []string
	err             error
}

func (s *stubRuleApplier) Apply(ctx context.Context, id string) error {
	s.orders = append(s.orders, id)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func TestOrderRuleConsumers_applyTheRulesOnce(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	apply := &stubRuleApplier{}
	created := consumers.NewOrderRuleSalesOrderCreatedConsumer(processed, apply, &stubDLQPublisher{})
	changed := consumers.NewOrderRuleSalesOrderStatusChangedConsumer(processed, apply, &stubDLQPublisher{})
	payload, err := json.Marshal(events.SalesOrderStatusChanged{Base: events.Base{EventID: "evt-2"}, TenantID: "tenant-1", SalesOrderID: "so-2"})
	require.NoError(t, err)

	created.Handle(entityActionMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1"))
	changed.Handle(&nats.Msg{Subject: "oms.sales_order.status_changed", Data: payload})

	assert.Equal(t, []string{"so-1", "so-2"}, apply.orders)
	assert.Equal(t, []string{"tenant-1", "tenant-1"}, apply.tenants)
	assert.Equal(t, []string{"evt-1|" + consumers.OrderRuleSalesOrderCreatedConsumerName,
		"evt-2|" + consumers.OrderRuleSalesOrderStatusChangedConsumerName}, processed.marked)
}

func TestOrderRuleConsumer_failureIsNotMarkedDone(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewOrderRuleSalesOrderCreatedConsumer(processed, &stubRuleApplier{err: errors.New("db down")}, &stubDLQPublisher{})

	c.Handle(entityActionMsg(t, events.SalesOrderCreated.Subject, "evt-1", "so-1"))

	assert.Empty(t, processed.marked)
}

func TestOrderRuleConsumer_dropsABadPayload(t *testing.T) {
	apply := &stubRuleApplier{}
	c := consumers.NewOrderRuleSalesOrderStatusChangedConsumer(&stubProcessedEvents{processed: map[string]bool{}}, apply, &stubDLQPublisher{})

	c.Handle(&nats.Msg{Data: []byte("{")})

	assert.Empty(t, apply.orders)
}
