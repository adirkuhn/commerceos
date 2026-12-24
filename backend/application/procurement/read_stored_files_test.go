package procurement_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appprocurement "github.com/adirkuhn/commerceos/application/procurement"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
)

func TestReadStoredFiles_Document_readsTheDocumentsStoredFile(t *testing.T) {
	docs := &stubDocumentRepo{findResult: &procurementDomain.PurchaseOrderDocument{ID: "document-1", FileURL: "private:tenant-1/a.pdf", FileName: "order.pdf", ContentType: "application/pdf"}}
	storage := &stubFileStorage{getData: []byte("%PDF-1.7")}
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), docs, &stubReceivingRecordRepo{}, storage)

	f, err := uc.Document(context.Background(), "document-1")

	require.NoError(t, err)
	assert.Equal(t, "order.pdf", f.Name)
	assert.Equal(t, "application/pdf", f.ContentType)
	assert.Equal(t, []byte("%PDF-1.7"), f.Data)
	assert.Equal(t, "private:tenant-1/a.pdf", storage.gotURL)
}

func TestReadStoredFiles_Document_notFound(t *testing.T) {
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), &stubDocumentRepo{findErr: procurementDomain.ErrDocumentNotFound}, &stubReceivingRecordRepo{}, &stubFileStorage{})
	_, err := uc.Document(context.Background(), "missing")
	assert.ErrorIs(t, err, procurementDomain.ErrDocumentNotFound)
}

func TestReadStoredFiles_Document_storageFailure(t *testing.T) {
	docs := &stubDocumentRepo{findResult: &procurementDomain.PurchaseOrderDocument{ID: "document-1", FileURL: "private:x"}}
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), docs, &stubReceivingRecordRepo{}, &stubFileStorage{getErr: errors.New("gone")})
	_, err := uc.Document(context.Background(), "document-1")
	assert.Error(t, err)
}

func TestReadStoredFiles_Document_tooLarge(t *testing.T) {
	docs := &stubDocumentRepo{findResult: &procurementDomain.PurchaseOrderDocument{ID: "document-1", FileURL: "private:x"}}
	storage := &stubFileStorage{getData: make([]byte, appprocurement.MaxDocumentBytes+1)}
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), docs, &stubReceivingRecordRepo{}, storage)
	_, err := uc.Document(context.Background(), "document-1")
	assert.Error(t, err, "never more than an upload may be")
}

func TestReadStoredFiles_ReceivingInvoice_readsTheInvoiceFile(t *testing.T) {
	recs := &stubReceivingRecordRepo{findResult: &procurementDomain.ReceivingRecord{ID: "rec-1", InvoiceFileURL: "private:tenant-1/i.jpg", InvoiceFileName: "invoice.jpg", ContentType: "image/jpeg"}}
	storage := &stubFileStorage{getData: []byte{0xff, 0xd8, 0xff}}
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), &stubDocumentRepo{}, recs, storage)

	f, err := uc.ReceivingInvoice(context.Background(), "rec-1")

	require.NoError(t, err)
	assert.Equal(t, "invoice.jpg", f.Name)
	assert.Equal(t, "image/jpeg", f.ContentType)
	assert.Equal(t, "private:tenant-1/i.jpg", storage.gotURL)
}

func TestReadStoredFiles_ReceivingInvoice_notFound(t *testing.T) {
	uc := appprocurement.NewReadStoredFilesUseCase(newMockGormDB(t), &stubDocumentRepo{}, &stubReceivingRecordRepo{findErr: procurementDomain.ErrReceivingRecordNotFound}, &stubFileStorage{})
	_, err := uc.ReceivingInvoice(context.Background(), "missing")
	assert.ErrorIs(t, err, procurementDomain.ErrReceivingRecordNotFound)
}
