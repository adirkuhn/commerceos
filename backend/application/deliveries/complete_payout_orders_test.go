package deliveries_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakeStatusUpdater struct {
	calls map[string]appoms.UpdateSalesOrderInput
	err   error
}

func (f *fakeStatusUpdater) Execute(_ context.Context, id string, in appoms.UpdateSalesOrderInput) (*omsDomain.SalesOrder, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.calls[id] = in
	return &omsDomain.SalesOrder{ID: id}, nil
}

func TestOrderCompleter_CompletesADeliveredOrder(t *testing.T) {
	orders := fakeOrders{
		"so-shipped":    {ID: "so-shipped", Status: omsDomain.SalesOrderStatusShipped},
		"so-processing": {ID: "so-processing", Status: omsDomain.SalesOrderStatusProcessing},
		"so-onhold":     {ID: "so-onhold", Status: omsDomain.SalesOrderStatusOnHold},
		"so-done":       {ID: "so-done", Status: omsDomain.SalesOrderStatusCompleted},
		"so-cancelled":  {ID: "so-cancelled", Status: omsDomain.SalesOrderStatusCancelled},
		"so-refunded":   {ID: "so-refunded", Status: omsDomain.SalesOrderStatusRefunded},
		"so-unpaid":     {ID: "so-unpaid", Status: omsDomain.SalesOrderStatusAwaitingPayment},
	}
	updater := &fakeStatusUpdater{calls: map[string]appoms.UpdateSalesOrderInput{}}
	c := deliveries.NewOrderCompleter(orders, updater, clock)

	for id := range orders {
		require.NoError(t, c.Complete(context.Background(), id), id)
	}
	require.NoError(t, c.Complete(context.Background(), "so-deleted"), "a deleted order is skipped")

	assert.ElementsMatch(t, []string{"so-shipped", "so-processing", "so-onhold"}, keys(updater.calls))
	in := updater.calls["so-shipped"]
	assert.Equal(t, omsDomain.SalesOrderStatusCompleted, *in.Status)
	assert.Equal(t, fixedNow, *in.DateCompleted)
}

func TestOrderCompleter_ReportsAFailedUpdate(t *testing.T) {
	updater := &fakeStatusUpdater{calls: map[string]appoms.UpdateSalesOrderInput{}, err: errors.New("woo down")}
	c := deliveries.NewOrderCompleter(fakeOrders{"so-1": {ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}}, updater, clock)

	assert.Error(t, c.Complete(context.Background(), "so-1"))
}

type fakeCompleter struct{ done []string }

func (f *fakeCompleter) Complete(_ context.Context, id string) error {
	f.done = append(f.done, id)
	return nil
}

func TestCompletePayoutOrders(t *testing.T) {
	ctx := ctxAs(tenant.RoleCustomerUser)
	payouts := newFakePayoutRepo(nil)
	payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Status: deliveriesDomain.PayoutOpen, Lines: []deliveriesDomain.PayoutLine{{SalesOrderID: "so-1"}, {SalesOrderID: "so-2"}}}
	payouts.stored["p-void"] = &deliveriesDomain.Payout{ID: "p-void", Status: deliveriesDomain.PayoutVoided, Lines: []deliveriesDomain.PayoutLine{{SalesOrderID: "so-3"}}}
	completer := &fakeCompleter{}
	uc := deliveries.NewCompletePayoutOrdersUseCase(newMockGormDB(t, 3), payouts, completer)

	require.NoError(t, uc.Execute(ctx, "p-1"))
	assert.Equal(t, []string{"so-1", "so-2"}, completer.done)

	require.NoError(t, uc.Execute(ctx, "p-void"))
	assert.Equal(t, []string{"so-1", "so-2"}, completer.done, "a payment voided before it was applied completes nothing")

	assert.True(t, errors.Is(uc.Execute(ctx, "p-x"), deliveriesDomain.ErrPayoutNotFound))
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
