package procurement

import (
	"context"
	"fmt"
	"io"

	"gorm.io/gorm"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// StoredFile is an uploaded file read back: its name and type as
// uploaded, and its bytes.
type StoredFile struct {
	Name        string
	ContentType string
	Data        []byte
}

// ReadStoredFilesUseCase reads back the files uploaded to purchase orders
// (documents and receiving invoices). They are private: the API serves
// them to the shop's own users only, never by a public URL.
type ReadStoredFilesUseCase struct {
	db        *gorm.DB
	documents procurementDomain.PurchaseOrderDocumentRepository
	receiving procurementDomain.ReceivingRecordRepository
	storage   pmsDomain.FileStorage
}

func NewReadStoredFilesUseCase(db *gorm.DB, documents procurementDomain.PurchaseOrderDocumentRepository, receiving procurementDomain.ReceivingRecordRepository, storage pmsDomain.FileStorage) *ReadStoredFilesUseCase {
	return &ReadStoredFilesUseCase{db: db, documents: documents, receiving: receiving, storage: storage}
}

// Document is a purchase order document's file.
func (uc *ReadStoredFilesUseCase) Document(ctx context.Context, id string) (*StoredFile, error) {
	var ref string
	f := &StoredFile{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		doc, err := uc.documents.FindByID(ctx, id)
		if err != nil {
			return err
		}
		ref, f.Name, f.ContentType = doc.FileURL, doc.FileName, doc.ContentType
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("purchaseOrderDocumentFile: %w", err)
	}
	if f.Data, err = uc.read(ctx, ref); err != nil {
		return nil, fmt.Errorf("purchaseOrderDocumentFile: %w", err)
	}
	return f, nil
}

// ReceivingInvoice is the invoice file a receiving record was made from.
func (uc *ReadStoredFilesUseCase) ReceivingInvoice(ctx context.Context, id string) (*StoredFile, error) {
	var ref string
	f := &StoredFile{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		rec, err := uc.receiving.FindByID(ctx, id)
		if err != nil {
			return err
		}
		ref, f.Name, f.ContentType = rec.InvoiceFileURL, rec.InvoiceFileName, rec.ContentType
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("receivingInvoiceFile: %w", err)
	}
	if f.Data, err = uc.read(ctx, ref); err != nil {
		return nil, fmt.Errorf("receivingInvoiceFile: %w", err)
	}
	return f, nil
}

// read reads a stored file, at most an upload's size.
func (uc *ReadStoredFilesUseCase) read(ctx context.Context, ref string) ([]byte, error) {
	rc, err := uc.storage.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDocumentBytes {
		return nil, fmt.Errorf("stored file is larger than %d bytes", MaxDocumentBytes)
	}
	return data, nil
}
