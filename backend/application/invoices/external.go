package invoices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithFiles sets where external invoices' originals are kept.
func (s *Service) WithFiles(files pms.FileStorage) *Service {
	s.files = files
	return s
}

// ExternalInput is an invoice made elsewhere, as typed: who was billed and
// the lines (Draft; its payment term and issue date are not used), and the
// number and dates it was given there.
type ExternalInput struct {
	Draft   DraftInput
	Number  string
	Date    time.Time
	DueDate *time.Time
	// FXRateMicros is the rate it was booked at elsewhere, in another
	// currency than the shop's (nil: the rate of its date).
	FXRateMicros *int64
	// SalesOrderID is the shop's order it invoices, when that order is
	// here too; nil for none.
	SalesOrderID *string
}

// Upload is an original as uploaded.
type Upload struct {
	Name string
	Data []byte
}

// Original is an external invoice's original, read back.
type Original struct {
	Name        string
	ContentType string
	Data        []byte
}

// RecordExternal records an invoice made elsewhere, with its original
// when one is given. The original is stored first and removed again when
// the invoice cannot be saved.
func (s *Service) RecordExternal(ctx context.Context, in ExternalInput, file *Upload) (*invoices.Invoice, error) {
	stored, err := s.storeOriginal(ctx, file)
	if err != nil {
		return nil, fmt.Errorf("recordExternalInvoice: %w", err)
	}
	var out invoices.Invoice
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv := invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, CreatedAt: s.now().UTC()}
		if err := s.fillExternal(ctx, &inv, in); err != nil {
			return err
		}
		inv.File = stored
		if err := s.repo.Create(ctx, &inv); err != nil {
			return err
		}
		out = inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceExternalRecorded, inv.ID, eventrecord.Data{
			"number": inv.Number, "gross_minor_units": inv.Totals().Gross, "currency": inv.Currency, "has_file": stored != nil,
		})
	})
	if err != nil {
		s.dropOriginal(ctx, stored)
		return nil, fmt.Errorf("recordExternalInvoice: %w", err)
	}
	return &out, nil
}

// UpdateExternal changes an external invoice until money is recorded
// against it. A new original replaces the old one; dropFile removes it.
func (s *Service) UpdateExternal(ctx context.Context, id string, in ExternalInput, file *Upload, dropFile bool) (*invoices.Invoice, error) {
	stored, err := s.storeOriginal(ctx, file)
	if err != nil {
		return nil, fmt.Errorf("updateExternalInvoice: %w", err)
	}
	var out invoices.Invoice
	var replaced *invoices.ExternalFile
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := inv.CanReviseExternal(); err != nil {
			return err
		}
		before := *inv
		inv.Status, inv.Number = invoices.Draft, ""
		if err := s.fillExternal(ctx, inv, in); err != nil {
			return err
		}
		if in.SalesOrderID == nil {
			// A change by hand keeps the order it invoices.
			inv.SalesOrderID = before.SalesOrderID
		}
		switch {
		case stored != nil:
			inv.File, replaced = stored, before.File
		case dropFile:
			inv.File, replaced = nil, before.File
		}
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceExternalUpdated, inv.ID, eventrecord.NewChanges().
			Set("number", before.Number, inv.Number).
			Set("issue_date", dateString(before.IssueDate), dateString(inv.IssueDate)).
			Set("due_date", dateString(before.DueDate), dateString(inv.DueDate)).
			Set("currency", before.Currency, inv.Currency).
			Set("line_count", len(before.Lines), len(inv.Lines)).
			Set("has_file", before.File != nil, inv.File != nil))
	})
	if err != nil {
		s.dropOriginal(ctx, stored)
		return nil, fmt.Errorf("updateExternalInvoice: %w", err)
	}
	s.dropOriginal(ctx, replaced)
	return &out, nil
}

// DeleteExternal deletes an external invoice and its original, until money
// is recorded against it.
func (s *Service) DeleteExternal(ctx context.Context, id string) error {
	var file *invoices.ExternalFile
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := inv.CanReviseExternal(); err != nil {
			return err
		}
		file = inv.File
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceExternalDeleted, id)
	})
	if err != nil {
		return fmt.Errorf("deleteExternalInvoice: %w", err)
	}
	s.dropOriginal(ctx, file)
	return nil
}

// ExternalOriginal reads an external invoice's original back.
func (s *Service) ExternalOriginal(ctx context.Context, id string) (*Original, error) {
	var file *invoices.ExternalFile
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if !inv.External {
			return invoices.ErrNotExternal
		}
		file = inv.File
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("externalInvoiceOriginal: %w", err)
	}
	if file == nil || s.files == nil {
		return nil, fmt.Errorf("externalInvoiceOriginal: %w", invoices.ErrExternalNoFile)
	}
	r, err := s.files.Get(ctx, file.URL)
	if err != nil {
		return nil, fmt.Errorf("externalInvoiceOriginal: %w", err)
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, invoices.MaxExternalFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("externalInvoiceOriginal: %w", err)
	}
	return &Original{Name: file.Name, ContentType: http.DetectContentType(data), Data: data}, nil
}

// fillExternal applies the input over inv and records it as external.
func (s *Service) fillExternal(ctx context.Context, inv *invoices.Invoice, in ExternalInput) error {
	draft := in.Draft
	draft.IssueDate, draft.LayoutID = nil, nil
	if err := s.fillFields(ctx, inv, draft); err != nil {
		return err
	}
	inv.LayoutID, inv.SalesOrderID, inv.RecurringID, inv.CreditsInvoiceID = nil, in.SalesOrderID, nil, nil
	if err := inv.RecordExternal(in.Number, in.Date, in.DueDate); err != nil {
		return err
	}
	if in.FXRateMicros != nil {
		if err := fx.CheckChosenRate(in.FXRateMicros); err != nil {
			return err
		}
		inv.FXRateMicros = in.FXRateMicros
	}
	return s.fixRate(ctx, inv, *inv.IssueDate)
}

// storeOriginal checks and stores an upload; nil when there is none.
func (s *Service) storeOriginal(ctx context.Context, file *Upload) (*invoices.ExternalFile, error) {
	if file == nil {
		return nil, nil
	}
	if err := invoices.CheckExternalFile(http.DetectContentType(file.Data), len(file.Data)); err != nil {
		return nil, err
	}
	if s.files == nil {
		return nil, errors.New("no file storage")
	}
	name := filepath.Base(filepath.Clean("/" + file.Name))
	if name == "/" || name == "." {
		name = "original"
	}
	url, err := s.files.Save(ctx, tenant.IDFromContext(ctx), "original"+filepath.Ext(name), bytes.NewReader(file.Data))
	if err != nil {
		return nil, err
	}
	return &invoices.ExternalFile{URL: url, Name: name}, nil
}

// dropOriginal removes a stored original; a failure leaves an orphan file,
// never a broken invoice, so it is only logged.
func (s *Service) dropOriginal(ctx context.Context, file *invoices.ExternalFile) {
	if file == nil || s.files == nil {
		return
	}
	if err := s.files.Delete(ctx, file.URL); err != nil {
		log.Printf("invoices: removing an external invoice's original: %v", err)
	}
}

func dateString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

// originalSetter stores only an external invoice's original, leaving its
// lines and amounts alone (repositories.InvoiceRepo).
type originalSetter interface {
	SetExternalFile(ctx context.Context, id string, file *invoices.ExternalFile) error
}

// AttachExternalOriginal adds the original to an external invoice that has
// none yet, paid or not: the file changes nothing in its amounts or the
// books. An invoice that already has one keeps it.
func (s *Service) AttachExternalOriginal(ctx context.Context, id string, file Upload) (*invoices.Invoice, error) {
	setter, ok := s.repo.(originalSetter)
	if !ok {
		return nil, errors.New("attachExternalOriginal: the invoice store cannot keep originals")
	}
	stored, err := s.storeOriginal(ctx, &file)
	if err != nil {
		return nil, fmt.Errorf("attachExternalOriginal: %w", err)
	}
	var out invoices.Invoice
	kept := false
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if !inv.External {
			return invoices.ErrNotExternal
		}
		if inv.File != nil {
			out = *inv
			return nil
		}
		if err := setter.SetExternalFile(ctx, id, stored); err != nil {
			return err
		}
		inv.File, kept = stored, true
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceExternalUpdated, inv.ID, eventrecord.NewChanges().
			Set("has_file", false, true))
	})
	if err != nil || !kept {
		s.dropOriginal(ctx, stored)
	}
	if err != nil {
		return nil, fmt.Errorf("attachExternalOriginal: %w", err)
	}
	return &out, nil
}
