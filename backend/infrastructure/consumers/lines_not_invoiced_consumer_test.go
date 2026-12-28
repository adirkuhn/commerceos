package consumers_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubLinesNotifier struct {
	got     []appinvoices.LinesNotInvoiced
	tenants []string
}

func (s *stubLinesNotifier) Execute(ctx context.Context, l appinvoices.LinesNotInvoiced) error {
	s.got = append(s.got, l)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return nil
}

func linesNotInvoicedMsg(t *testing.T, data map[string]any) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{
		Base: events.Base{EventID: "evt-1", OccurredAt: time.Now()}, Type: events.InvoiceLinesNotInvoiced,
		TenantID: "tenant-1", EntityID: "inv-1", Data: data,
	})
	require.NoError(t, err)
	return &nats.Msg{Subject: events.InvoiceLinesNotInvoiced.Subject, Data: payload}
}

func TestLinesNotInvoicedConsumer_tellsTheShopOnce(t *testing.T) {
	n := &stubLinesNotifier{}
	c := consumers.NewLinesNotInvoicedConsumer(&rememberingProcessed{done: map[string]bool{}}, n, &stubDLQPublisher{})
	msg := linesNotInvoicedMsg(t, map[string]any{"sales_order_id": "order-1", "order_number": "1042", "items": []string{"Product C"}})

	c.Handle(msg)
	c.Handle(msg)

	require.Len(t, n.got, 1, "a redelivery tells nothing new")
	assert.Equal(t, appinvoices.LinesNotInvoiced{SalesOrderID: "order-1", OrderNumber: "1042", Items: []string{"Product C"}}, n.got[0])
	assert.Equal(t, "tenant-1", n.tenants[0])
}

func TestLinesNotInvoicedConsumer_dropsAPayloadWithoutItsOrder(t *testing.T) {
	n := &stubLinesNotifier{}
	c := consumers.NewLinesNotInvoicedConsumer(&rememberingProcessed{done: map[string]bool{}}, n, &stubDLQPublisher{})

	c.Handle(linesNotInvoicedMsg(t, map[string]any{"items": []string{"Product C"}}))

	assert.Empty(t, n.got)
}
