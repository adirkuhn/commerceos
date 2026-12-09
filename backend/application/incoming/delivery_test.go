package incoming_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

type stubDeliveries struct {
	byOrder map[string][]incoming.Delivery
	booked  map[string][]string
}

func (s stubDeliveries) BookedWithoutDelivery(_ context.Context, purchaseOrderID string) ([]string, error) {
	return s.booked[purchaseOrderID], nil
}

func (s stubDeliveries) ForOrder(_ context.Context, purchaseOrderID string) ([]incoming.Delivery, error) {
	return s.byOrder[purchaseOrderID], nil
}

var orderDeliveries = stubDeliveries{byOrder: map[string][]incoming.Delivery{
	"po-1": {{ID: "delivery-march", Quantity: 60, Value: 60000}, {ID: "delivery-april", Quantity: 40, Value: 40000}},
	"po-2": {{ID: "delivery-other"}},
}, booked: map[string][]string{"po-1": {"doc-booked-1", "doc-po"}}}

func orderInvoice(d deps, status incoming.Status) string {
	rec, po := "rec-1", "po-1"
	d.repo.byID["doc-po"] = incoming.Document{ID: "doc-po", Kind: incoming.PurchaseInvoice, Status: status, Currency: "EUR",
		ReceivingRecordID: &rec, PurchaseOrderID: &po}
	d.repo.order = append(d.repo.order, "doc-po")
	return "doc-po"
}

func TestDeliveries_ListsTheOrdersDeliveries(t *testing.T) {
	d := newDeps()
	id := orderInvoice(d, incoming.Draft)
	svc := d.svc(t).WithDeliveries(orderDeliveries)

	got, err := svc.Deliveries(shopCtx(), id)

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "delivery-march", got[0].ID)
}

func TestDeliveries_NoneForADocumentWithoutAnOrder(t *testing.T) {
	d := newDeps()
	d.repo.byID["doc-x"] = incoming.Document{ID: "doc-x", Kind: incoming.Receipt, Status: incoming.Draft, Currency: "EUR"}
	got, err := d.svc(t).WithDeliveries(orderDeliveries).Deliveries(shopCtx(), "doc-x")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestSetDelivery_LinksOneOfTheOrdersDeliveries(t *testing.T) {
	d := newDeps()
	id := orderInvoice(d, incoming.Draft)
	svc := d.svc(t).WithDeliveries(orderDeliveries)

	doc, err := svc.SetDelivery(shopCtx(), id, appincoming.DeliveryInput{DeliveryID: str("delivery-april")})

	require.NoError(t, err)
	require.NotNil(t, doc.DeliveryID)
	assert.Equal(t, "delivery-april", *doc.DeliveryID)
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "incoming.document.delivery_set", e.Subject)

	doc, err = svc.SetDelivery(shopCtx(), id, appincoming.DeliveryInput{})
	require.NoError(t, err)
	assert.Nil(t, doc.DeliveryID, "nil unlinks")
}

func TestSetDelivery_RefusesAnotherOrdersDelivery(t *testing.T) {
	d := newDeps()
	id := orderInvoice(d, incoming.Draft)

	_, err := d.svc(t).WithDeliveries(orderDeliveries).SetDelivery(shopCtx(), id, appincoming.DeliveryInput{DeliveryID: str("delivery-other")})

	assert.ErrorIs(t, err, incoming.ErrUnknownDelivery)
	assert.Nil(t, d.repo.byID[id].DeliveryID)
}

func TestSetDelivery_OnlyOnADraft(t *testing.T) {
	d := newDeps()
	id := orderInvoice(d, incoming.Booked)
	_, err := d.svc(t).WithDeliveries(orderDeliveries).SetDelivery(shopCtx(), id, appincoming.DeliveryInput{DeliveryID: str("delivery-march")})
	assert.ErrorIs(t, err, incoming.ErrNotDraft)
}

// Naming (or un-naming) a delivery changes what the order's booked
// invoices without one clear, so the event lists them to post again.
func TestSetDelivery_NamesTheOrdersBookedInvoicesToPostAgain(t *testing.T) {
	d := newDeps()
	id := orderInvoice(d, incoming.Draft)
	svc := d.svc(t).WithDeliveries(orderDeliveries)

	_, err := svc.SetDelivery(shopCtx(), id, appincoming.DeliveryInput{DeliveryID: str("delivery-march")})

	require.NoError(t, err)
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, []any{"doc-booked-1"}, e.Data()["repost_document_ids"], "itself left out")
}
