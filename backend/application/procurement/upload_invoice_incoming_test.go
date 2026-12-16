package procurement_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	"github.com/adirkuhn/commerceos/domain/dedupe"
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

func (o orderDeliveries) BookedWithoutDelivery(context.Context, string) ([]string, error) {
	return nil, nil
}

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

// draftHere is Incoming holding one draft of the uploaded file already
// (mailed before), which adopts the receiving.
type draftHere struct {
	incomingCreates
	doc     incoming.Document
	adopted []string
}

func (r *draftHere) Get(_ context.Context, id string) (*incoming.Document, error) {
	d := r.doc
	return &d, nil
}

func (r *draftHere) FindExisting(_ context.Context, in []incoming.Candidate) ([]dedupe.Match, error) {
	if len(in) == 1 && len(in[0].Files) == 1 && in[0].Source == incoming.SourcePurchaseOrder {
		return []dedupe.Match{{Index: 0, ID: r.doc.ID}}, nil
	}
	return nil, nil
}

func (r *draftHere) AdoptReceiving(_ context.Context, id, receivingID string, supplierID, _ *string, sha string) ([]incoming.Attachment, error) {
	r.adopted = append(r.adopted, id+">"+receivingID+":"+*supplierID+":"+sha[:6])
	return []incoming.Attachment{{URL: "mem://mailed-copy"}}, nil
}

func TestUploadInvoice_AFileMailedBeforeIsThatDraftsReceiving(t *testing.T) {
	docs, outbox, files := &draftHere{doc: incoming.Document{ID: "mailed-1", Kind: incoming.PurchaseInvoice, Status: incoming.Draft}},
		&eventrecordtest.Outbox{}, &stubFileStorage{}
	po := &procurementDomain.PurchaseOrder{ID: "po-1", SupplierID: strPtr("sup-1"), CurrencyCode: "EUR"}
	uc := appprocurement.NewUploadInvoiceUseCase(newMockGormDBN(t, 2), &stubPurchaseOrderRepo{findResult: po},
		&stubReceivingRecordRepo{}, &stubReceivingParsingJobRepo{}, files, outbox).WithIncoming(docs).WithDedupe(docs, docs)

	_, err := uc.Execute(context.Background(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: "po-1", FileName: "invoice.pdf", ContentType: "application/pdf", Data: strings.NewReader("%PDF-1.4"),
	})

	require.NoError(t, err)
	assert.Empty(t, docs.created, "no second draft")
	require.Len(t, docs.adopted, 1)
	assert.True(t, strings.HasPrefix(docs.adopted[0], "mailed-1>receiving-record-1:sup-1:"))
	assert.Equal(t, "mem://mailed-copy", files.deletedURL, "the draft's own copy goes; the receiving keeps the file")
	assert.Equal(t, []string{"incoming.document.source_linked", "procurement.receiving_record.created"}, outbox.Subjects())
}

func TestUploadInvoice_ABookedDocumentWithTheFileGetsADraftOfItsOwn(t *testing.T) {
	docs := &draftHere{doc: incoming.Document{ID: "booked-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked}}
	po := &procurementDomain.PurchaseOrder{ID: "po-1", SupplierID: strPtr("sup-1"), CurrencyCode: "EUR"}
	uc := appprocurement.NewUploadInvoiceUseCase(newMockGormDBN(t, 2), &stubPurchaseOrderRepo{findResult: po},
		&stubReceivingRecordRepo{}, &stubReceivingParsingJobRepo{}, &stubFileStorage{}, &eventrecordtest.Outbox{}).WithIncoming(docs).WithDedupe(docs, docs)

	_, err := uc.Execute(context.Background(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: "po-1", FileName: "invoice.pdf", ContentType: "application/pdf", Data: strings.NewReader("%PDF-1.4"),
	})

	require.NoError(t, err)
	assert.Len(t, docs.created, 1, "linking a booked one would change its booking: it is proposed as a duplicate instead")
	assert.Empty(t, docs.adopted)
}

// The same invoice uploaded to an order again: the document that holds it
// through the first receiving stays the one, no second draft is started.
func TestUploadInvoice_AnInvoiceReceivedBeforeGetsNoSecondDraft(t *testing.T) {
	first := "receiving-record-0"
	docs, outbox := &draftHere{doc: incoming.Document{ID: "received-1", Kind: incoming.PurchaseInvoice, Status: incoming.Draft,
		ReceivingRecordID: &first}}, &eventrecordtest.Outbox{}
	po := &procurementDomain.PurchaseOrder{ID: "po-1", SupplierID: strPtr("sup-1"), CurrencyCode: "EUR"}
	uc := appprocurement.NewUploadInvoiceUseCase(newMockGormDBN(t, 2), &stubPurchaseOrderRepo{findResult: po},
		&stubReceivingRecordRepo{}, &stubReceivingParsingJobRepo{}, &stubFileStorage{}, outbox).WithIncoming(docs).WithDedupe(docs, docs)

	_, err := uc.Execute(context.Background(), appprocurement.UploadInvoiceInput{
		PurchaseOrderID: "po-1", FileName: "invoice.pdf", ContentType: "application/pdf", Data: strings.NewReader("%PDF-1.4"),
	})

	require.NoError(t, err)
	assert.Empty(t, docs.created, "no second draft")
	assert.Empty(t, docs.adopted, "the first receiving keeps it")
	assert.Equal(t, []string{"incoming.document.source_linked", "procurement.receiving_record.created"}, outbox.Subjects())
}
