package deliveries

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// FileUpload is one file sent with a request.
type FileUpload struct {
	Name string
	Data []byte
}

// PayoutFilesUseCase keeps proofs of payment with courier payments
// (owners and admins).
type PayoutFilesUseCase struct {
	db      *gorm.DB
	payouts deliveriesDomain.PayoutRepository
	files   deliveriesDomain.PayoutFileRepository
	storage deliveriesDomain.FileStorage
	outbox  eventrecord.Enqueuer
	now     func() time.Time
}

func NewPayoutFilesUseCase(db *gorm.DB, payouts deliveriesDomain.PayoutRepository, files deliveriesDomain.PayoutFileRepository, storage deliveriesDomain.FileStorage, outbox eventrecord.Enqueuer, now func() time.Time) *PayoutFilesUseCase {
	return &PayoutFilesUseCase{db: db, payouts: payouts, files: files, storage: storage, outbox: outbox, now: now}
}

// AddFile checks the file, stores it, then records it with the payment;
// the stored file is dropped again when recording fails.
func (uc *PayoutFilesUseCase) AddFile(ctx context.Context, payoutID string, up FileUpload) (*deliveriesDomain.PayoutFile, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("addPayoutFile: %w", deliveriesDomain.ErrCourierForbidden)
	}
	contentType := http.DetectContentType(up.Data)
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = contentType[:i]
	}
	if err := deliveriesDomain.CheckPayoutFile(contentType, int64(len(up.Data))); err != nil {
		return nil, fmt.Errorf("addPayoutFile: %w", err)
	}
	var p *deliveriesDomain.Payout
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		p, err = uc.payouts.Get(ctx, payoutID)
		if err != nil {
			return err
		}
		_, err = deliveriesDomain.NewPayoutFile(p, up.Name, contentType, int64(len(up.Data)), "", uc.now())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("addPayoutFile: %w", err)
	}
	name := filepath.Base(strings.TrimSpace(up.Name))
	url, err := uc.storage.Save(ctx, tenant.IDFromContext(ctx), name, bytes.NewReader(up.Data))
	if err != nil {
		return nil, fmt.Errorf("addPayoutFile: store: %w", err)
	}
	var f *deliveriesDomain.PayoutFile
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if f, err = deliveriesDomain.NewPayoutFile(p, name, contentType, int64(len(up.Data)), url, uc.now()); err != nil {
			return err
		}
		if err := uc.files.AddFile(ctx, f); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutFileAdded, p.ID, eventrecord.NewChanges().
			Set("file_id", nil, f.ID).Set("file_name", nil, f.FileName))
	})
	if err != nil {
		uc.dropStored(ctx, url)
		return nil, fmt.Errorf("addPayoutFile: %w", err)
	}
	return f, nil
}

// StoredFile is a kept file read back: its name and type as kept, and its
// bytes.
type StoredFile struct {
	Name        string
	ContentType string
	Data        []byte
}

// OpenFile reads a proof of payment back, for anyone who may see the
// payment (PayoutsUseCase.Get).
func (uc *PayoutFilesUseCase) OpenFile(ctx context.Context, payoutID, fileID string) (*StoredFile, error) {
	var f *deliveriesDomain.PayoutFile
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		f, err = uc.files.GetFile(ctx, payoutID, fileID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("openPayoutFile: %w", err)
	}
	rc, err := uc.storage.Get(ctx, f.URL)
	if err != nil {
		return nil, fmt.Errorf("openPayoutFile: %w", err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, deliveriesDomain.MaxPayoutFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("openPayoutFile: %w", err)
	}
	if len(data) > deliveriesDomain.MaxPayoutFileBytes {
		return nil, fmt.Errorf("openPayoutFile: stored file is larger than %d bytes", deliveriesDomain.MaxPayoutFileBytes)
	}
	return &StoredFile{Name: f.FileName, ContentType: f.ContentType, Data: data}, nil
}

// RemoveFile takes the file off the payment, then deletes its bytes.
func (uc *PayoutFilesUseCase) RemoveFile(ctx context.Context, payoutID, fileID string) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("removePayoutFile: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var f *deliveriesDomain.PayoutFile
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if f, err = uc.files.GetFile(ctx, payoutID, fileID); err != nil {
			return err
		}
		if err := uc.files.RemoveFile(ctx, payoutID, fileID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutFileRemoved, payoutID, eventrecord.NewChanges().
			Set("file_id", f.ID, nil).Set("file_name", f.FileName, nil))
	})
	if err != nil {
		return fmt.Errorf("removePayoutFile: %w", err)
	}
	uc.dropStored(ctx, f.URL)
	return nil
}

// dropStored deletes stored bytes no record points at; a failure leaves
// an orphan file, which is logged rather than failing the request.
func (uc *PayoutFilesUseCase) dropStored(ctx context.Context, url string) {
	if err := uc.storage.Delete(ctx, url); err != nil {
		log.Printf("payout files: delete stored file: %v", err)
	}
}
