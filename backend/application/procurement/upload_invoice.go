package procurement

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	incomingDomain "github.com/adirkuhn/commerceos/domain/incoming"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type UploadInvoiceInput struct {
	PurchaseOrderID string
	FileName        string
	ContentType     string
	Data            io.Reader
}

// UploadInvoiceUseCase saves a supplier invoice (PDF/CSV/XLSX) against a PO
// and enqueues a ReceivingParsingJob -- same "save outside the tx, then one
// tenant.WithTenant block for the DB rows" shape as
// AttachDocumentToPurchaseOrderUseCase, so the record and its job are
// always created atomically.
type UploadInvoiceUseCase struct {
	db      *gorm.DB
	poRepo  procurementDomain.PurchaseOrderRepository
	recRepo procurementDomain.ReceivingRecordRepository
	jobRepo procurementDomain.ReceivingParsingJobRepository
	storage pmsDomain.FileStorage
	outbox  eventrecord.Enqueuer
	// incoming, when set, makes the upload the order's purchase invoice
	// in Incoming too: one record, linked to the receiving.
	incoming incomingDomain.Repository
	// deliveries, when set, preselect the order's only delivery no
	// invoice names yet.
	deliveries incomingDomain.Deliveries
	// existing and adopt, when set, link the receiving to the draft
	// already holding the file (mailed or uploaded before) instead of
	// starting a second one.
	existing dedupe.Finder[incomingDomain.Candidate]
	adopt    incomingDomain.ReceivingLinker
}

// WithDedupe makes an uploaded invoice that is a draft in Incoming
// already (the same file, mailed or uploaded before) that draft's
// receiving, rather than a second draft.
func (uc *UploadInvoiceUseCase) WithDedupe(existing dedupe.Finder[incomingDomain.Candidate], adopt incomingDomain.ReceivingLinker) *UploadInvoiceUseCase {
	uc.existing, uc.adopt = existing, adopt
	return uc
}

// WithDeliveries preselects the delivery a new invoice is for when only
// one of the order's deliveries is not invoiced yet; the user can change
// it on the purchase invoice.
func (uc *UploadInvoiceUseCase) WithDeliveries(d incomingDomain.Deliveries) *UploadInvoiceUseCase {
	uc.deliveries = d
	return uc
}

// WithIncoming makes every uploaded supplier invoice a draft purchase
// invoice in Incoming, linked to its receiving (the file stays there).
func (uc *UploadInvoiceUseCase) WithIncoming(repo incomingDomain.Repository) *UploadInvoiceUseCase {
	uc.incoming = repo
	return uc
}

func NewUploadInvoiceUseCase(
	db *gorm.DB,
	poRepo procurementDomain.PurchaseOrderRepository,
	recRepo procurementDomain.ReceivingRecordRepository,
	jobRepo procurementDomain.ReceivingParsingJobRepository,
	storage pmsDomain.FileStorage,
	outbox eventrecord.Enqueuer,
) *UploadInvoiceUseCase {
	return &UploadInvoiceUseCase{db: db, poRepo: poRepo, recRepo: recRepo, jobRepo: jobRepo, storage: storage, outbox: outbox}
}

func (uc *UploadInvoiceUseCase) Execute(ctx context.Context, in UploadInvoiceInput) (*procurementDomain.ReceivingParsingJob, error) {
	var tenantID string
	var supplierID *string
	var currency string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		po, err := uc.poRepo.FindByID(ctx, in.PurchaseOrderID)
		if err != nil {
			return err
		}
		supplierID, currency = po.SupplierID, po.CurrencyCode
		tenantID = tenant.IDFromContext(ctx)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("uploadInvoice: %w", err)
	}

	// Buffered (not streamed) so the same bytes can be hashed for duplicate
	// detection and then handed to storage -- invoices are small enough
	// (PDF/CSV/XLSX) that this isn't a memory concern.
	data, err := io.ReadAll(in.Data)
	if err != nil {
		return nil, fmt.Errorf("uploadInvoice: %w", err)
	}
	contentHash := sha256.Sum256(data)
	contentHashHex := hex.EncodeToString(contentHash[:])

	url, err := uc.storage.Save(ctx, tenantID, in.FileName, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("uploadInvoice: %w", err)
	}

	var job procurementDomain.ReceivingParsingJob
	var removed []string
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		removed = nil
		duplicates, err := uc.recRepo.FindDuplicateCandidates(ctx, contentHashHex, in.PurchaseOrderID, supplierID)
		if err != nil {
			return err
		}
		now := time.Now()
		rec := procurementDomain.ReceivingRecord{
			TenantID: tenant.IDFromContext(ctx), PurchaseOrderID: in.PurchaseOrderID,
			InvoiceFileURL: url, InvoiceFileName: in.FileName, ContentType: in.ContentType,
			Status:      procurementDomain.ReceivingRecordStatusPendingReview,
			ContentHash: contentHashHex, IsPotentialDuplicate: len(duplicates) > 0,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := uc.recRepo.Create(ctx, &rec); err != nil {
			return err
		}
		job = procurementDomain.ReceivingParsingJob{
			TenantID: tenant.IDFromContext(ctx), ReceivingRecordID: rec.ID,
			Status: procurementDomain.ReceivingParsingJobPending, CreatedAt: now,
		}
		if err := uc.jobRepo.Create(ctx, &job); err != nil {
			return err
		}
		if removed, err = uc.linkIncoming(ctx, rec, supplierID, currency, now); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ReceivingRecordCreated, rec.ID, eventrecord.Data{
			"purchase_order_id": in.PurchaseOrderID, "content_type": rec.ContentType,
			"parsing_job_id": job.ID, "potential_duplicate": rec.IsPotentialDuplicate,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("uploadInvoice: %w", err)
	}
	for _, u := range removed {
		if err := uc.storage.Delete(ctx, u); err != nil {
			log.Printf("uploadInvoice: delete a file the receiving holds now: %v", err)
		}
	}
	return &job, nil
}

// linkIncoming starts the receiving's purchase invoice in Incoming, for
// the supplier of the order, in the order's currency; or, when the file
// is a draft there already, links that draft to the receiving. It returns
// the stored files of that draft's copies of the file, to delete once
// the transaction is done.
func (uc *UploadInvoiceUseCase) linkIncoming(ctx context.Context, rec procurementDomain.ReceivingRecord, supplierID *string, currency string, now time.Time) ([]string, error) {
	if uc.incoming == nil {
		return nil, nil
	}
	if currency == "" {
		currency = "EUR"
	}
	var delivery *string
	if uc.deliveries != nil {
		all, err := uc.deliveries.ForOrder(ctx, rec.PurchaseOrderID)
		if err != nil {
			return nil, err
		}
		delivery = incomingDomain.OpenDelivery(all)
	}
	id, received, err := uc.storedDraft(ctx, rec, supplierID)
	if err != nil {
		return nil, err
	}
	if received != "" {
		// The same invoice received before (uploaded to an order again):
		// its document stays the one; this receiving is flagged a
		// potential duplicate.
		return nil, eventrecord.Record(ctx, uc.outbox, events.IncomingDocumentSourceLinked, received, eventrecord.Data{
			"source": incomingDomain.SourcePurchaseOrder, "purchase_order_id": rec.PurchaseOrderID,
		})
	}
	if id != "" {
		gone, err := uc.adopt.AdoptReceiving(ctx, id, rec.ID, supplierID, delivery, rec.ContentHash)
		if err != nil {
			return nil, err
		}
		urls := make([]string, len(gone))
		for i, a := range gone {
			urls[i] = a.URL
		}
		return urls, eventrecord.Record(ctx, uc.outbox, events.IncomingDocumentSourceLinked, id, eventrecord.Data{
			"source": incomingDomain.SourcePurchaseOrder, "purchase_order_id": rec.PurchaseOrderID,
		})
	}
	doc, err := incomingDomain.New(rec.TenantID, incomingDomain.PurchaseInvoice, currency, now)
	if err != nil {
		return nil, err
	}
	doc.SupplierID, doc.ReceivingRecordID, doc.DeliveryID = supplierID, &rec.ID, delivery
	if err := uc.incoming.Create(ctx, doc); err != nil {
		return nil, err
	}
	return nil, eventrecord.Record(ctx, uc.outbox, events.IncomingDocumentCreated, doc.ID, eventrecord.Data{
		"kind": string(doc.Kind), "files": 1, "purchase_order_id": rec.PurchaseOrderID,
		"delivery_preselected": doc.DeliveryID != nil,
	})
}

// storedDraft is the draft purchase invoice in Incoming already holding
// the receiving's file, of the order's supplier or none, and no receiving
// of its own; "" when there is none. A booked one is left alone: linking
// it would change its booking. received is the document that holds the
// file through a receiving already (the invoice uploaded to an order
// before), "" when none does.
func (uc *UploadInvoiceUseCase) storedDraft(ctx context.Context, rec procurementDomain.ReceivingRecord, supplierID *string) (draft, received string, err error) {
	if uc.existing == nil || uc.adopt == nil || rec.ContentHash == "" {
		return "", "", nil
	}
	found, err := uc.existing.FindExisting(ctx, []incomingDomain.Candidate{{Kind: incomingDomain.PurchaseInvoice, SupplierID: supplierID,
		Files: []string{rec.ContentHash}, Source: incomingDomain.SourcePurchaseOrder}})
	if err != nil || len(found) == 0 {
		return "", "", err
	}
	d, err := uc.incoming.Get(ctx, found[0].ID)
	if err != nil {
		return "", "", err
	}
	if d.ReceivingRecordID != nil && *d.ReceivingRecordID != rec.ID {
		return "", d.ID, nil
	}
	if d.Status != incomingDomain.Draft || d.Kind != incomingDomain.PurchaseInvoice || d.ReceivingRecordID != nil {
		return "", "", nil
	}
	return d.ID, "", nil
}
