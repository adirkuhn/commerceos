package incoming

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Finder finds, for a batch of documents a source is about to store,
// those already stored from any source (incoming.MatchExisting): it reads
// the documents holding one of the batch's files or of one of its
// suppliers once, by index. Every call runs in the caller's tenant
// transaction.
type Finder struct {
	Store incoming.DedupeStore
}

var _ dedupe.Finder[incoming.Candidate] = Finder{}

func (f Finder) FindExisting(ctx context.Context, in []incoming.Candidate) ([]dedupe.Match, error) {
	files, suppliers := incoming.LookupKeys(in)
	if len(files)+len(suppliers) == 0 {
		return nil, nil
	}
	stored, err := f.Store.DedupeCandidates(ctx, files, suppliers)
	if err != nil {
		return nil, err
	}
	return incoming.MatchExisting(in, stored), nil
}

// Locks reads how far the books are locked.
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// Dedupe is what finding and merging documents stored twice needs.
type Dedupe struct {
	Store    incoming.DedupeStore
	Refs     dedupe.RefStore
	Merger   incoming.Merger
	Bookings incoming.Bookings
	Locks    Locks
	// NotDuplicates are the pairs the shop said are two documents; nil
	// suspects every pair.
	NotDuplicates dedupe.NotDuplicateStore
}

// WithDedupe looks, before a document is stored from an upload or a
// mail, for the same document already stored, and lets the shop list and
// merge documents stored twice.
func (s *Service) WithDedupe(d Dedupe) *Service {
	s.dedupe = &d
	return s
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// existing is the stored document the candidate is (Finder), or "".
func (s *Service) existing(ctx context.Context, c incoming.Candidate) (string, error) {
	if s.dedupe == nil {
		return "", nil
	}
	m, err := Finder{Store: s.dedupe.Store}.FindExisting(ctx, []incoming.Candidate{c})
	if err != nil || len(m) == 0 {
		return "", err
	}
	return m[0].ID, nil
}

// Upload is Create for files the shop sends: when a document already
// stored holds every one of the files (the same file uploaded, mailed or
// imported before), that document is returned and nothing is stored;
// stored says which.
//
//events:delegated Create raises incoming.document.created; linking a source raises incoming.document.source_linked, a merge incoming.document.deleted and incoming.document.merged
func (s *Service) Upload(ctx context.Context, kind incoming.Kind, currency string, uploads []Upload) (*incoming.Document, bool, error) {
	if len(uploads) > 0 && s.dedupe != nil {
		c := incoming.Candidate{Kind: kind, Source: incoming.SourceUpload}
		for _, u := range uploads {
			c.Files = append(c.Files, hashOf(u.Data))
		}
		var found *incoming.Document
		err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
			id, err := s.existing(ctx, c)
			if err != nil || id == "" {
				return err
			}
			found, err = s.repo.Get(ctx, id)
			return err
		})
		if err != nil {
			return nil, false, fmt.Errorf("uploadIncoming: %w", err)
		}
		if found != nil {
			return found, true, nil
		}
	}
	d, err := s.Create(ctx, kind, currency, uploads)
	return d, false, err
}

// LinkSource records that a source delivered the document already
// stored: the ids it gave it (refs, none when it gives none), and the
// event. Runs in the caller's tenant transaction.
func (s *Service) linkSource(ctx context.Context, id, source string, refs []dedupe.Ref) error {
	if len(refs) > 0 && s.dedupe != nil && s.dedupe.Refs != nil {
		if err := s.dedupe.Refs.Add(ctx, refs); err != nil {
			return err
		}
	}
	return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentSourceLinked, id, eventrecord.Data{"source": source})
}

// LinkSource records that source delivered the document id again (the
// bookkeeping import linking a record to a document already stored).
func (s *Service) LinkSource(ctx context.Context, id, source string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, id); err != nil {
			return err
		}
		return s.linkSource(ctx, id, source, nil)
	})
	if err != nil {
		return fmt.Errorf("linkIncomingSource: %w", err)
	}
	return nil
}

// FindExisting is the stored document the candidate is, if any (see
// incoming.MatchExisting).
func (s *Service) FindExisting(ctx context.Context, c incoming.Candidate) (string, bool, error) {
	var id string
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		id, err = s.existing(ctx, c)
		return err
	})
	if err != nil {
		return "", false, fmt.Errorf("findExistingIncoming: %w", err)
	}
	return id, id != "", nil
}

// SuspectedDuplicates lists the documents that look stored twice, with
// why; read-only.
func (s *Service) SuspectedDuplicates(ctx context.Context) ([]incoming.Pair, error) {
	if s.dedupe == nil {
		return []incoming.Pair{}, nil
	}
	var all []incoming.Stored
	var not dedupe.NotDuplicates
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		if all, err = s.dedupe.Store.AllStored(ctx); err != nil {
			return err
		}
		not, err = s.notDuplicates(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listIncomingDuplicates: %w", err)
	}
	pairs := incoming.Suspected(all)
	out := make([]incoming.Pair, 0, len(pairs))
	for _, p := range pairs {
		if !not.Has(p.Keep.ID, p.Drop.ID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// notDuplicates are the pairs the shop said are two documents, in the
// caller's tenant transaction; none without the store.
func (s *Service) notDuplicates(ctx context.Context) (dedupe.NotDuplicates, error) {
	if s.dedupe == nil || s.dedupe.NotDuplicates == nil {
		return nil, nil
	}
	return s.dedupe.NotDuplicates.NotDuplicates(ctx, dedupe.EntityIncomingDocument)
}

// apart leaves out of dups the documents the shop said are not d's
// duplicates.
func apart(id string, dups []incoming.Duplicate, not dedupe.NotDuplicates) []incoming.Duplicate {
	if len(not) == 0 {
		return dups
	}
	out := dups[:0:0]
	for _, x := range dups {
		if !not.Has(id, x.Document.ID) {
			out = append(out, x)
		}
	}
	return out
}

// MarkNotDuplicate records, on the shop's click, that the two documents
// suspected of being one stored twice are two different documents: both
// stay, and the pair is no longer suspected (the lists of duplicates, a
// document's warning, the list's mark).
func (s *Service) MarkNotDuplicate(ctx context.Context, id, otherID string) error {
	if s.dedupe == nil || s.dedupe.NotDuplicates == nil {
		return ErrDedupeOff
	}
	if id == otherID {
		return fmt.Errorf("markIncomingNotDuplicate: %w", dedupe.ErrNotDuplicateSame)
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		for _, x := range []string{id, otherID} {
			if _, err := s.repo.Get(ctx, x); err != nil {
				return err
			}
		}
		if err := s.dedupe.NotDuplicates.MarkNotDuplicate(ctx, dedupe.EntityIncomingDocument, dedupe.PairOf(id, otherID)); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentMarkedNotDuplicate, id, eventrecord.Data{"other_id": otherID})
	})
	if err != nil {
		return fmt.Errorf("markIncomingNotDuplicate: %w", err)
	}
	return nil
}

// ErrDedupeOff means the service was built without what merging needs.
var ErrDedupeOff = fmt.Errorf("incoming: documents are not merged by this service")

// Merge folds the document dropID into keepID, on the shop's click: keepID
// keeps its own fields and lines and fills its empty ones from dropID,
// takes over everything hanging on it (incoming.Merger), and dropID is
// deleted. The journal is never edited: the events make the posting
// consumer reverse dropID's entry and post again keepID's, the payments
// moved and their bank transactions. Refused (incoming.CheckMerge,
// incoming.CheckLocked) when dropID's payments do not fit keepID or its
// bookings are locked.
func (s *Service) Merge(ctx context.Context, keepID, dropID string) (*incoming.Document, error) {
	if s.dedupe == nil {
		return nil, ErrDedupeOff
	}
	if keepID == dropID {
		return nil, fmt.Errorf("mergeIncoming: %w", incoming.ErrMergeSame)
	}
	var out *incoming.Document
	var urls []string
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
		if err := incoming.CheckMerge(*keep, *drop, now); err != nil {
			return err
		}
		repost := []string{source(posting.IncomingDocument, drop.ID), source(posting.IncomingDocument, keep.ID)}
		moved := movedOff(*drop)
		if err := s.checkRemovable(ctx, *drop, moved); err != nil {
			return err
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
		for _, a := range merged.Removed {
			urls = append(urls, a.URL)
		}
		thumbs, err := s.forgetThumbnails(ctx, merged.Removed)
		if err != nil {
			return err
		}
		urls = append(urls, thumbs...)
		if out, err = s.repo.Get(ctx, keep.ID); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.outbox, events.IncomingDocumentDeleted, drop.ID,
			eventrecord.Data{"kind": string(drop.Kind), "merged_into": keep.ID}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentMerged, keep.ID, eventrecord.Data{
			"merged_id": drop.ID, "payments": len(drop.Payments), "files": merged.Files, "repost": append(repost, moved...),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("mergeIncoming: %w", err)
	}
	for _, u := range urls {
		s.deleteFile(ctx, u)
	}
	return out, nil
}

// movedOff are the posting sources of what hangs on d: its payments and
// their bank transactions.
func movedOff(d incoming.Document) []string {
	var out []string
	for _, p := range d.Payments {
		out = append(out, source(posting.IncomingPayment, p.ID))
		if p.BankTransactionID != nil {
			out = append(out, source(posting.BankTransaction, *p.BankTransactionID))
		}
	}
	return out
}

// checkRemovable refuses removing d (incoming.CheckLocked) when its own
// entry, or one of moved's, is locked. Runs in the caller's tenant
// transaction.
func (s *Service) checkRemovable(ctx context.Context, d incoming.Document, moved []string) error {
	booked, err := s.dedupe.Bookings.BookedOn(ctx, append([]string{source(posting.IncomingDocument, d.ID)}, moved...))
	if err != nil {
		return err
	}
	lock, err := s.dedupe.Locks.Lock(ctx)
	if err != nil {
		return err
	}
	return incoming.CheckLocked(d, booked, lock)
}

func source(t posting.SourceType, id string) string { return string(t) + ":" + id }
