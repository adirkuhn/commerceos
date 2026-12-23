// Package storedfiles moves business documents saved publicly, before
// private storage existed, into private storage (cmd/move-private-files).
package storedfiles

import (
	"context"
	"errors"
	"fmt"
	"log"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// DefaultBatchSize is how many rows are listed at a time.
const DefaultBatchSize = 200

// Options choose what a run does. Without Apply nothing is copied,
// written or moved: the run only counts.
type Options struct {
	Apply bool
	// ArchivePublic moves the public copy of every file whose row points
	// at its private copy (rows moved by this run or an earlier one), as
	// long as no row anywhere still points at the public copy. Needs Apply.
	ArchivePublic bool
	BatchSize     int
}

// Counts are one location's outcome.
type Counts struct {
	// Found rows still point at a public file.
	Found int
	// Movable of them are files of their tenant this storage saved (dry
	// run); NotMovable are not and are left alone.
	Movable, NotMovable int
	// Moved rows now point at the private copy; Failed could not be
	// copied or updated; Changed were changed by someone else meanwhile.
	Moved, Failed, Changed int
	// PublicArchived public copies were moved to old-public/ (or were already gone);
	// PublicKept were kept because a row still points at them.
	PublicArchived, PublicKept int
}

// Report is a run's outcome per location.
type Report struct {
	Counts map[storedfiles.Location]Counts
}

// MoveUseCase moves the files; see Execute.
type MoveUseCase struct {
	db     *gorm.DB
	rows   storedfiles.Repository
	mover  storedfiles.Mover
	outbox eventrecord.Enqueuer
}

func NewMoveUseCase(db *gorm.DB, rows storedfiles.Repository, mover storedfiles.Mover, outbox eventrecord.Enqueuer) *MoveUseCase {
	return &MoveUseCase{db: db, rows: rows, mover: mover, outbox: outbox}
}

// Execute goes through every location in batches. Each file is copied
// first (server side, same key), then its row is pointed at the copy in
// a transaction of the row's tenant, with the row's event. The public
// copy is only archived later, for rows whose update committed. A row
// already private is never listed again, so running twice is harmless.
func (uc *MoveUseCase) Execute(ctx context.Context, opts Options) (*Report, error) {
	if opts.BatchSize <= 0 {
		opts.BatchSize = DefaultBatchSize
	}
	admin := tenant.WithSuperAdmin(ctx)
	report := &Report{Counts: map[storedfiles.Location]Counts{}}
	for _, loc := range storedfiles.Locations {
		c, err := uc.moveLocation(admin, loc, opts)
		report.Counts[loc] = c
		if err != nil {
			return report, fmt.Errorf("movePrivateFiles: %s: %w", loc, err)
		}
	}
	if !opts.Apply || !opts.ArchivePublic {
		return report, nil
	}
	for _, loc := range storedfiles.Locations {
		c := report.Counts[loc]
		err := uc.archivePublic(admin, loc, opts.BatchSize, &c)
		report.Counts[loc] = c
		if err != nil {
			return report, fmt.Errorf("movePrivateFiles: archive public %s: %w", loc, err)
		}
	}
	return report, nil
}

func (uc *MoveUseCase) moveLocation(admin context.Context, loc storedfiles.Location, opts Options) (Counts, error) {
	var c Counts
	after := ""
	for {
		var batch []storedfiles.Ref
		err := tenant.WithTenant(admin, uc.db, func(ctx context.Context) error {
			var err error
			batch, err = uc.rows.ListPublic(ctx, loc, after, opts.BatchSize)
			return err
		})
		if err != nil {
			return c, err
		}
		if len(batch) == 0 {
			return c, nil
		}
		for _, ref := range batch {
			c.Found++
			uc.moveOne(admin, ref, opts.Apply, &c)
		}
		after = batch[len(batch)-1].Key
	}
}

// moveOne moves one row's file; its outcome goes in c (a row's failure
// never stops the run).
func (uc *MoveUseCase) moveOne(admin context.Context, ref storedfiles.Ref, apply bool, c *Counts) {
	if !apply {
		if _, err := uc.mover.PrivateRef(ref.TenantID, ref.Value); err != nil {
			c.NotMovable++
			return
		}
		c.Movable++
		return
	}
	private, err := uc.mover.CopyToPrivate(admin, ref.TenantID, ref.Value)
	if errors.Is(err, storedfiles.ErrNotMovable) {
		c.NotMovable++
		log.Printf("move-private-files: %s %s (tenant %s): not this storage's public file, left alone", ref.Location, ref.Key, ref.TenantID)
		return
	}
	if err != nil {
		c.Failed++
		log.Printf("move-private-files: %s %s (tenant %s): copy: %v", ref.Location, ref.Key, ref.TenantID, err)
		return
	}
	var replaced bool
	err = tenant.WithTenant(tenant.AsTenant(admin, ref.TenantID), uc.db, func(ctx context.Context) error {
		var err error
		if replaced, err = uc.rows.Replace(ctx, ref, private); err != nil || !replaced {
			return err
		}
		return uc.record(ctx, ref)
	})
	switch {
	case err != nil:
		c.Failed++
		log.Printf("move-private-files: %s %s (tenant %s): update: %v", ref.Location, ref.Key, ref.TenantID, err)
	case !replaced:
		c.Changed++
		log.Printf("move-private-files: %s %s (tenant %s): changed meanwhile, left alone", ref.Location, ref.Key, ref.TenantID)
	default:
		c.Moved++
	}
}

// record raises the event of the entity whose file moved. A thumbnail is
// a picture made from a file, not an entity's: none.
func (uc *MoveUseCase) record(ctx context.Context, ref storedfiles.Ref) error {
	switch ref.Location {
	case storedfiles.IncomingAttachment:
		return eventrecord.Record(ctx, uc.outbox, events.IncomingAttachmentMadePrivate, ref.RowID, eventrecord.Data{"document_id": ref.OwnerID})
	case storedfiles.ExternalInvoiceOriginal:
		return eventrecord.Record(ctx, uc.outbox, events.InvoiceOriginalMadePrivate, ref.OwnerID)
	case storedfiles.PurchaseOrderDocument:
		return eventrecord.Record(ctx, uc.outbox, events.PurchaseOrderDocumentMadePrivate, ref.OwnerID)
	case storedfiles.ReceivingInvoice:
		return eventrecord.Record(ctx, uc.outbox, events.ReceivingRecordInvoiceMadePrivate, ref.OwnerID)
	case storedfiles.PayoutFile:
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryPayoutFileMadePrivate, ref.OwnerID, eventrecord.Data{"file_id": ref.RowID})
	case storedfiles.DiscardPhoto:
		return eventrecord.Record(ctx, uc.outbox, events.DiscardRecordPhotoMadePrivate, ref.OwnerID)
	case storedfiles.IncomingThumbnail:
		return nil
	}
	return fmt.Errorf("record: unknown location %q", ref.Location)
}

// archivePublic moves the public copies of loc's private files that no
// row points at any more.
func (uc *MoveUseCase) archivePublic(admin context.Context, loc storedfiles.Location, batchSize int, c *Counts) error {
	after := ""
	for {
		var batch []storedfiles.Ref
		err := tenant.WithTenant(admin, uc.db, func(ctx context.Context) error {
			var err error
			batch, err = uc.rows.ListPrivate(ctx, loc, after, batchSize)
			return err
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, ref := range batch {
			if err := uc.archiveOne(admin, ref, c); err != nil {
				return err
			}
		}
		after = batch[len(batch)-1].Key
	}
}

func (uc *MoveUseCase) archiveOne(admin context.Context, ref storedfiles.Ref, c *Counts) error {
	var still int64
	err := tenant.WithTenant(admin, uc.db, func(ctx context.Context) error {
		var err error
		still, err = uc.rows.CountReferences(ctx, uc.mover.PublicURL(ref.Value))
		return err
	})
	if err != nil {
		return err
	}
	if still > 0 {
		c.PublicKept++
		return nil
	}
	if err := uc.mover.ArchivePublic(admin, ref.Value); err != nil {
		c.Failed++
		log.Printf("move-private-files: %s %s (tenant %s): archive public copy: %v", ref.Location, ref.Key, ref.TenantID, err)
		return nil
	}
	c.PublicArchived++
	return nil
}
