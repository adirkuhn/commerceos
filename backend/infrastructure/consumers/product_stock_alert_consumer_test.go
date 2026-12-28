package consumers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubStockWatcher struct {
	calls, tenants []string
	err            error
}

func (s *stubStockWatcher) Execute(ctx context.Context, skuID string) error {
	s.calls, s.tenants = append(s.calls, skuID), append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

// #341: each stock change is checked once, under its tenant.
func TestProductStockAlertConsumer(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	w := &stubStockWatcher{}
	c := consumers.NewProductStockAlertConsumer(processed, w, &stubDLQPublisher{})

	c.Handle(newStockMsg(t, clearanceStockEvent()))
	require.Equal(t, []string{"sku-1"}, w.calls)
	require.Equal(t, []string{"tenant-1"}, w.tenants)
	require.Equal(t, []string{"evt-1|inventory-stock-changed-stock-alerts"}, processed.marked)

	again := &stubStockWatcher{}
	c = consumers.NewProductStockAlertConsumer(&stubProcessedEvents{processed: map[string]bool{"evt-1|inventory-stock-changed-stock-alerts": true}}, again, &stubDLQPublisher{})
	c.Handle(newStockMsg(t, clearanceStockEvent()))
	require.Empty(t, again.calls, "the same event delivered twice is checked once")
}

func TestProductStockAlertConsumer_failureIsNotMarked(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	c := consumers.NewProductStockAlertConsumer(processed, &stubStockWatcher{err: errors.New("db down")}, &stubDLQPublisher{})

	c.Handle(newStockMsg(t, clearanceStockEvent()))
	require.Empty(t, processed.marked)
}
