package invoices

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Finder finds, for a batch of invoices a source is about to store, those
// already stored from any source (invoices.MatchExisting): it reads the
// invoices of the batch's numbers once, by index. Every call runs in the
// caller's tenant transaction.
type Finder struct {
	Store invoices.DedupeStore
}

var _ dedupe.Finder[invoices.Candidate] = Finder{}

func (f Finder) FindExisting(ctx context.Context, in []invoices.Candidate) ([]dedupe.Match, error) {
	keys := invoices.NumberKeys(in)
	if len(keys) == 0 {
		return nil, nil
	}
	stored, err := f.Store.DedupeCandidates(ctx, keys)
	if err != nil {
		return nil, err
	}
	return invoices.MatchExisting(in, stored), nil
}

// Locks reads how far the books are locked.
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// Dedupe is what finding and merging invoices stored twice needs.
type Dedupe struct {
	Store    invoices.DedupeStore
	Merger   invoices.Merger
	Bookings invoices.Bookings
	Locks    Locks
}

// WithDedupe lets imports find an invoice already stored before they
// store it again, and the shop list and merge invoices stored twice.
func (s *Service) WithDedupe(d Dedupe) *Service {
	s.dedupe = &d
	return s
}

// ErrDedupeOff means the service was built without what merging needs.
var ErrDedupeOff = fmt.Errorf("invoices: invoices are not merged by this service")

// FindExisting maps the candidates a source is about to store to the
// invoices already stored that they are (see invoices.MatchExisting):
// one read for the batch.
func (s *Service) FindExisting(ctx context.Context, in []invoices.Candidate) ([]dedupe.Match, error) {
	if s.dedupe == nil || len(in) == 0 {
		return nil, nil
	}
	var out []dedupe.Match
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		out, err = Finder{Store: s.dedupe.Store}.FindExisting(ctx, in)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("findExistingInvoices: %w", err)
	}
	return out, nil
}

// LinkSource records that source delivered the invoice id again (the
// bookkeeping import linking a record to an invoice already stored, which
// keeps that link itself): nothing about the invoice changes.
func (s *Service) LinkSource(ctx context.Context, id, source string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceSourceLinked, id, eventrecord.Data{"source": source})
	})
	if err != nil {
		return fmt.Errorf("linkInvoiceSource: %w", err)
	}
	return nil
}

// SuspectedDuplicates lists the invoices that look stored twice, with
// why; read-only.
func (s *Service) SuspectedDuplicates(ctx context.Context) ([]invoices.Pair, error) {
	if s.dedupe == nil {
		return []invoices.Pair{}, nil
	}
	var all []invoices.Stored
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		all, err = s.dedupe.Store.AllStored(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listInvoiceDuplicates: %w", err)
	}
	return invoices.Suspected(all), nil
}

// Merge folds the invoice dropID into keepID, on the shop's click. An
// issued invoice is never edited and one issued in the shop's own series
// never deleted (invoices.CheckMerge): dropID is a draft or an invoice
// recorded from elsewhere. keepID, when a draft, fills its empty fields
// from dropID; it takes over everything hanging on dropID
// (invoices.Merger), and dropID is deleted. The journal is never edited:
// the events make the posting consumer reverse dropID's entry and post
// again keepID's, the payments moved and their bank transactions.
// Refused when dropID's payments do not fit keepID or what is removed is
// booked in a locked period (invoices.CheckLocked).
func (s *Service) Merge(ctx context.Context, keepID, dropID string) (*invoices.Invoice, error) {
	if s.dedupe == nil {
		return nil, ErrDedupeOff
	}
	if keepID == dropID {
		return nil, fmt.Errorf("mergeInvoices: %w", invoices.ErrMergeSame)
	}
	var out *invoices.Invoice
	var removed *invoices.ExternalFile
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		keep, err := s.repo.Get(ctx, keepID)
		if err != nil {
			return err
		}
		drop, err := s.repo.Get(ctx, dropID)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		if err := invoices.CheckMerge(*keep, *drop, now); err != nil {
			return err
		}
		repost := []string{source(posting.SalesInvoice, drop.ID), source(posting.SalesInvoice, keep.ID)}
		var moved []string
		for _, p := range drop.Payments {
			moved = append(moved, source(posting.InvoicePayment, p.ID))
			if p.BankTransactionID != nil {
				moved = append(moved, source(posting.BankTransaction, *p.BankTransactionID))
			}
		}
		booked, err := s.dedupe.Bookings.BookedOn(ctx, append([]string{repost[0]}, moved...))
		if err != nil {
			return err
		}
		lock, err := s.dedupe.Locks.Lock(ctx)
		if err != nil {
			return err
		}
		if err := invoices.CheckLocked(*drop, booked, lock); err != nil {
			return err
		}
		// A draft credit note's refunds go with it into a credit note of
		// the same invoice; into another's they are let go (#295).
		if drop.IsCreditNote() && (keep.CreditsInvoiceID == nil || *keep.CreditsInvoiceID != *drop.CreditsInvoiceID) {
			if err := s.unlinkCreditNote(ctx, *drop); err != nil {
				return err
			}
		}
		if m, changed := keep.MergedWith(*drop, now); changed {
			if err := s.repo.Update(ctx, &m); err != nil {
				return err
			}
		}
		merged, err := s.dedupe.Merger.Merge(ctx, keep.ID, drop.ID)
		if err != nil {
			return err
		}
		removed = merged.RemovedFile
		if out, err = s.repo.Get(ctx, keep.ID); err != nil {
			return err
		}
		deleted := events.InvoiceDeleted
		if drop.External {
			deleted = events.InvoiceExternalDeleted
		}
		if err := eventrecord.Record(ctx, s.outbox, deleted, drop.ID, eventrecord.Data{"merged_into": keep.ID}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceMerged, keep.ID, eventrecord.Data{
			"merged_id": drop.ID, "payments": merged.Payments, "repost": append(repost, moved...),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("mergeInvoices: %w", err)
	}
	s.dropOriginal(ctx, removed)
	return out, nil
}

func source(t posting.SourceType, id string) string { return string(t) + ":" + id }
