package procurement_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	"github.com/adirkuhn/commerceos/domain/incoming"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

// incomingCreates records the documents made; only Create is used.
type incomingCreates struct {
	incoming.Repository
	created []incoming.Document
}

func (r *incomingCreates) Create(_ context.Context, d *incoming.Document) error {
	d.ID = "incoming-1"
	r.created = append(r.created, *d)
	return nil
}

func TestUploadInvoice_IsAlsoThePurchaseInvoiceInIncoming(t *testing.T) {
	docs, outbox := &incomingCreates{}, &eventrecordtest.Outbox{}
	po := &procurementDomain.PurchaseOrder{ID: "po-1", SupplierID: strPtr("sup-1"), CurrencyCode: "USD"}
	uc := appprocurement.NewUploadInvoiceUseCase(newMockGormDBN(t, 2), &stubPurchaseOrderRepo{findResult: po},
		&stubReceivingRecordRepo{}, &stubReceivingParsingJobRepo{}, &stubFileStorage{}, outbox).WithIncoming(docs)

	_, err := uc.Execute(context.Background(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: "po-1", FileName: "invoice.pdf", ContentType: "application/pdf", Data: strings.NewReader("%PDF-1.4"),
	})

	require.NoError(t, err)
	require.Len(t, docs.created, 1)
	d := docs.created[0]
	assert.Equal(t, incoming.PurchaseInvoice, d.Kind)
	assert.Equal(t, incoming.Draft, d.Status)
	assert.Equal(t, "sup-1", *d.SupplierID)
	assert.Equal(t, "USD", d.Currency)
	assert.Equal(t, "receiving-record-1", *d.ReceivingRecordID)
	assert.Equal(t, []string{"incoming.document.created", "procurement.receiving_record.created"}, outbox.Subjects())
}

type orderDeliveries map[string][]incoming.Delivery

func (o orderDeliveries) ForOrder(_ context.Context, purchaseOrderID string) ([]incoming.Delivery, error) {
	return o[purchaseOrderID], nil
}

func (o orderDeliveries) BookedWithoutDelivery(context.Context, string) ([]string, error) { return nil, nil }

func uploadWithDeliveries(t *testing.T, deliveries orderDeliveries) incoming.Document {
	t.Helper()
	docs := &incomingCreates{}
	po := &procurementDomain.PurchaseOrder{ID: "po-1", CurrencyCode: "EUR"}
	uc := appprocurement.NewUploadInvoiceUseCase(newMockGormDBN(t, 2), &stubPurchaseOrderRepo{findResult: po},
		&stubReceivingRecordRepo{}, &stubReceivingParsingJobRepo{}, &stubFileStorage{}, &eventrecordtest.Outbox{}).
		WithIncoming(docs).WithDeliveries(deliveries)
	_, err := uc.Execute(context.Background(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: "po-1", FileName: "invoice.pdf", ContentType: "application/pdf", Data: strings.NewReader("%PDF-1.4"),
	})
	require.NoError(t, err)
	require.Len(t, docs.created, 1)
	return docs.created[0]
}

func TestUploadInvoice_PicksTheOrdersOnlyUninvoicedDelivery(t *testing.T) {
	d := uploadWithDeliveries(t, orderDeliveries{"po-1": {
		{ID: "delivery-march", InvoiceIDs: []string{"incoming-0"}}, {ID: "delivery-april"},
	}})
	require.NotNil(t, d.DeliveryID)
	assert.Equal(t, "delivery-april", *d.DeliveryID)
}

func TestUploadInvoice_LeavesTheDeliveryOpenWhenItIsNotClear(t *testing.T) {
	d := uploadWithDeliveries(t, orderDeliveries{"po-1": {{ID: "delivery-march"}, {ID: "delivery-april"}}})
	assert.Nil(t, d.DeliveryID)
}
