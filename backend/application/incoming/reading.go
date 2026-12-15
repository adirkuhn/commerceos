package incoming

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	suppliersapp "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SupplierCreator makes a supplier (application/suppliers, with its event).
type SupplierCreator interface {
	Execute(ctx context.Context, in suppliersapp.CreateSupplierInput) (*suppliersDomain.Supplier, error)
}

// SupplierFinder reads a supplier.
type SupplierFinder interface {
	FindByID(ctx context.Context, id string) (*suppliersDomain.Supplier, error)
}

// reading is what the service needs to have files read: without it
// documents are simply not read.
type reading struct {
	recs      incoming.RecognitionRepository
	memory    incoming.MemoryRepository
	suppliers SupplierFinder
	create    SupplierCreator
	// parties finds the supplier a reading names that is here already
	// (same VAT, KVK or IBAN number); nil makes a new one every time.
	parties dedupe.Finder[parties.Candidate]
}

// WithSupplierMatching has "make supplier" use the supplier already here
// with the read VAT, KVK or IBAN number instead of making a second one.
// After WithReading.
func (s *Service) WithSupplierMatching(f dedupe.Finder[parties.Candidate]) *Service {
	if s.reading != nil {
		s.reading.parties = f
	}
	return s
}

// WithReading has new files read (application/incomingread does the
// reading, on the events this records), keeps what the user changes out
// of later readings, and learns from booked documents.
func (s *Service) WithReading(recs incoming.RecognitionRepository, memory incoming.MemoryRepository, suppliers SupplierFinder, create SupplierCreator) *Service {
	s.reading = &reading{recs: recs, memory: memory, suppliers: suppliers, create: create}
	return s
}

// requestRead marks a draft's reading pending and, when announce, asks
// for it (a new document is read on its incoming.document.created),
// unless a reading already filled it in (and force is false).
func (s *Service) requestRead(ctx context.Context, d incoming.Document, force, announce bool) error {
	if s.reading == nil || d.Status != incoming.Draft {
		return nil
	}
	rec, err := s.reading.recs.GetRecognition(ctx, d.ID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	switch {
	case rec == nil:
		rec = incoming.NewRecognition(d, now)
	case rec.Status == incoming.ReadDone && !force:
		return nil
	default:
		rec.Restart(now)
	}
	if err := s.reading.recs.SaveRecognition(ctx, rec); err != nil || !announce {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentReadRequested, d.ID)
}

// noteEdits keeps the fields a save changed out of later readings.
func (s *Service) noteEdits(ctx context.Context, before, after incoming.Document) error {
	if s.reading == nil {
		return nil
	}
	rec, err := s.reading.recs.GetRecognition(ctx, after.ID)
	if err != nil || rec == nil {
		return err
	}
	rec.NoteEdits(before, after)
	rec.UpdatedAt = s.now().UTC()
	return s.reading.recs.SaveRecognition(ctx, rec)
}

// endLineChoice drops a choice of lines once the draft is booked: it is
// about a draft's lines only.
func (s *Service) endLineChoice(ctx context.Context, id string) error {
	if s.reading == nil {
		return nil
	}
	rec, err := s.reading.recs.GetRecognition(ctx, id)
	if err != nil || rec == nil || !rec.DropLineChoice(s.now().UTC()) {
		return err
	}
	return s.reading.recs.SaveRecognition(ctx, rec)
}

// learn remembers what a booked document's supplier's lines got.
func (s *Service) learn(ctx context.Context, d incoming.Document) error {
	if s.reading == nil {
		return nil
	}
	return s.reading.memory.Remember(ctx, d.Lessons())
}

// Recognition is what reading a document's file did; nil when it was never
// read.
func (s *Service) Recognition(ctx context.Context, id string) (*incoming.Recognition, error) {
	if s.reading == nil {
		return nil, nil
	}
	var out *incoming.Recognition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.reading.recs.GetRecognition(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingRecognition: %w", err)
	}
	return out, nil
}

// ReadAgain has a draft's file read again; the fields the user changed
// stay theirs.
func (s *Service) ReadAgain(ctx context.Context, id string) (*incoming.Recognition, error) {
	if s.reading == nil {
		return nil, incoming.ErrReadingOff
	}
	var out *incoming.Recognition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		if len(d.Attachments) == 0 {
			return incoming.ErrNothingToRead
		}
		if err := s.requestRead(ctx, *d, true, true); err != nil {
			return err
		}
		out, err = s.reading.recs.GetRecognition(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("readIncomingAgain: %w", err)
	}
	return out, nil
}

// ChooseReadLines settles a draft's choice of lines (incoming.LineChoice):
// useReading takes the new reading's lines, else the draft keeps its own.
func (s *Service) ChooseReadLines(ctx context.Context, id string, useReading bool) (*incoming.Document, error) {
	if s.reading == nil {
		return nil, incoming.ErrReadingOff
	}
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		rec, err := s.reading.recs.GetRecognition(ctx, id)
		if err != nil {
			return err
		}
		if rec == nil {
			return incoming.ErrNoLineChoice
		}
		now, use := s.now().UTC(), "mine"
		if useReading {
			use = "reading"
			if err := rec.UseLineChoice(d, now); err != nil {
				return err
			}
			if err := s.repo.Update(ctx, d); err != nil {
				return err
			}
		} else if err := rec.KeepOwnLines(now); err != nil {
			return err
		}
		if err := s.reading.recs.SaveRecognition(ctx, rec); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentReadLinesChosen, id, eventrecord.Data{"use": use, "lines": len(out.Lines)})
	})
	if err != nil {
		return nil, fmt.Errorf("chooseReadLines: %w", err)
	}
	return out, nil
}

// SupplierFromReading makes a supplier of what a draft's file says about
// its sender, and makes it the draft's supplier when it has none. A
// supplier here already with the read VAT, KVK or IBAN number is used
// instead of making a second one.
func (s *Service) SupplierFromReading(ctx context.Context, id string) (*incoming.Document, error) {
	if s.reading == nil {
		return nil, incoming.ErrReadingOff
	}
	var read incoming.ReadSupplier
	// supplierID is the supplier here already that the reading names, or
	// the one made of it.
	var supplierID string
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		rec, err := s.reading.recs.GetRecognition(ctx, id)
		if err != nil {
			return err
		}
		if rec == nil || strings.TrimSpace(rec.Supplier.Name) == "" {
			return incoming.ErrNoSupplierRead
		}
		read = rec.Supplier
		if s.reading.parties == nil {
			return nil
		}
		ms, err := s.reading.parties.FindExisting(ctx, []parties.Candidate{{Keys: parties.Keys{Name: read.Name, Email: read.Email,
			VATNumber: read.VATNumber, KVKNumber: read.KVK, IBAN: read.IBAN, Postcode: read.Zipcode}}})
		if len(ms) == 1 {
			supplierID = ms[0].ID
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("supplierFromReading: %w", err)
	}
	if supplierID == "" {
		sup, err := s.reading.create.Execute(ctx, suppliersapp.CreateSupplierInput{
			Name: strings.TrimSpace(read.Name), Email: read.Email, Country: strings.ToUpper(read.Country), Status: suppliersDomain.SupplierStatusActive,
			Details: suppliersDomain.Details{Address1: read.Address1, Postcode: read.Zipcode, City: read.City, VATNumber: read.VATNumber, KVKNumber: read.KVK, IBAN: read.IBAN},
		})
		if err != nil {
			return nil, fmt.Errorf("supplierFromReading: %w", err)
		}
		supplierID = sup.ID
	}
	var out *incoming.Document
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		rec, err := s.reading.recs.GetRecognition(ctx, id)
		if err != nil {
			return err
		}
		if d.Status == incoming.Draft && d.SupplierID == nil && rec != nil {
			fields, err := rec.Apply(d, incoming.Proposal{SupplierID: incoming.Propose(supplierID, incoming.MarkRead)}, s.now().UTC())
			if err != nil {
				return err
			}
			if len(fields) > 0 {
				if err := s.repo.Update(ctx, d); err != nil {
					return err
				}
				if err := s.reading.recs.SaveRecognition(ctx, rec); err != nil {
					return err
				}
				if err := eventrecord.Record(ctx, s.outbox, events.IncomingDocumentUpdated, id, eventrecord.Data{"kind": string(d.Kind), "lines": len(d.Lines)}); err != nil {
					return err
				}
			}
		}
		out, err = s.repo.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("supplierFromReading: %w", err)
	}
	return out, nil
}

// SupplierHints is what a supplier's earlier documents and settings say
// a new document of a kind gets.
type SupplierHints struct {
	Memory                 incoming.SupplierMemory
	PaymentTermDays        *int
	DefaultLedgerAccountID *string
}

// Hints returns a supplier's hints, for filling in a draft as the user
// picks its supplier.
func (s *Service) Hints(ctx context.Context, supplierID string, kind incoming.Kind) (*SupplierHints, error) {
	if s.reading == nil {
		return &SupplierHints{}, nil
	}
	if !kind.Payable() {
		return nil, incoming.ErrInvalidKind
	}
	var out SupplierHints
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		sup, err := s.reading.suppliers.FindByID(ctx, supplierID)
		if err != nil {
			return err
		}
		out.PaymentTermDays, out.DefaultLedgerAccountID = sup.PaymentTermDays, sup.DefaultLedgerAccountID
		out.Memory, err = s.reading.memory.Memory(ctx, supplierID, kind)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingSupplierHints: %w", err)
	}
	return &out, nil
}
