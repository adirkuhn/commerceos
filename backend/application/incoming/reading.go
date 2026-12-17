package incoming

import (
	"context"
	"fmt"
	"slices"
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

// SupplierMatcher finds the supplier a reading names that is here
// already (application/parties.Finder): by a strong key, to use it, or by
// the same name only, to suggest it.
type SupplierMatcher interface {
	dedupe.Finder[parties.Candidate]
	SameName(ctx context.Context, c parties.Candidate) ([]parties.Party, error)
}

// reading is what the service needs to have files read: without it
// documents are simply not read.
type reading struct {
	recs      incoming.RecognitionRepository
	memory    incoming.MemoryRepository
	suppliers SupplierFinder
	create    SupplierCreator
	// parties finds the supplier a reading names that is here already
	// (same VAT, KVK or IBAN number), and those of the same name to
	// suggest; nil makes a new one every time.
	parties SupplierMatcher
}

// WithSupplierMatching has "make supplier" use the supplier already here
// with the read VAT, KVK or IBAN number instead of making a second one,
// and suggest those with the read name. After WithReading.
func (s *Service) WithSupplierMatching(f SupplierMatcher) *Service {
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

// readCandidate is the sender a reading read, as parties compares it.
func readCandidate(read incoming.ReadSupplier) parties.Candidate {
	return parties.Candidate{Keys: parties.Keys{Name: read.Name, Email: read.Email,
		VATNumber: read.VATNumber, KVKNumber: read.KVK, IBAN: read.IBAN, Postcode: read.Zipcode}}
}

// matchRead finds the supplier here the sender read is (by its VAT, KVK
// or IBAN number); else the suppliers here of its name that nothing else
// tells apart from it, to suggest (parties.SameName).
func (s *Service) matchRead(ctx context.Context, read incoming.ReadSupplier) (string, []parties.Party, error) {
	if s.reading.parties == nil {
		return "", nil, nil
	}
	c := readCandidate(read)
	ms, err := s.reading.parties.FindExisting(ctx, []parties.Candidate{c})
	if err != nil {
		return "", nil, err
	}
	if len(ms) == 1 {
		return ms[0].ID, nil, nil
	}
	same, err := s.reading.parties.SameName(ctx, c)
	return "", same, err
}

// SupplierSuggestions are the suppliers here with the name of a draft's
// sender read, when making a supplier of it would make a new one: the
// ones the duplicates list would propose on name with it (parties.ByName).
// Only suggestions: the user picks one (SupplierFromReading), or not.
func (s *Service) SupplierSuggestions(ctx context.Context, id string) ([]parties.Party, error) {
	if s.reading == nil {
		return nil, nil
	}
	var out []parties.Party
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil || d.Status != incoming.Draft {
			return err
		}
		rec, err := s.reading.recs.GetRecognition(ctx, id)
		if err != nil || rec == nil || strings.TrimSpace(rec.Supplier.Name) == "" {
			return err
		}
		_, out, err = s.matchRead(ctx, rec.Supplier)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingSupplierSuggestions: %w", err)
	}
	return out, nil
}

// SupplierFromReading makes a supplier of what a draft's file says about
// its sender, and makes it the draft's supplier when it has none. A
// supplier here already with the read VAT, KVK or IBAN number is used
// instead of making a second one. useID, one of the SupplierSuggestions,
// is used instead of making one; when there were suggestions, the choice
// is recorded.
func (s *Service) SupplierFromReading(ctx context.Context, id, useID string) (*incoming.Document, error) {
	if s.reading == nil {
		return nil, incoming.ErrReadingOff
	}
	var read incoming.ReadSupplier
	// supplierID is the supplier here already that the reading names, the
	// suggested one chosen, or the one made of the reading.
	var supplierID string
	var suggested []string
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
		matched, same, err := s.matchRead(ctx, read)
		if err != nil {
			return err
		}
		supplierID = matched
		for _, p := range same {
			suggested = append(suggested, p.ID)
		}
		if useID != "" {
			if !slices.Contains(suggested, useID) {
				return incoming.ErrSupplierNotSuggested
			}
			supplierID = useID
		}
		return nil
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
		changes := eventrecord.NewChanges()
		if d.Status == incoming.Draft && d.SupplierID == nil && rec != nil {
			fields, err := rec.Apply(d, incoming.Proposal{SupplierID: incoming.Propose(supplierID, incoming.MarkRead)}, s.now().UTC())
			if err != nil {
				return err
			}
			if len(fields) == 0 && useID != "" {
				// The user changed the supplier field before, which a
				// reading leaves alone; the suggestion picked is their own
				// choice.
				d.SupplierID = &supplierID
				fields = append(fields, incoming.FieldSupplier)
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
				changes = changes.Set("supplier_id", nil, supplierID)
			}
		}
		if len(suggested) > 0 {
			use := "new"
			if useID != "" {
				use = "existing"
			}
			if err := eventrecord.Record(ctx, s.outbox, events.IncomingDocumentReadSupplierChosen, id,
				eventrecord.Data{"use": use, "reason": string(parties.ByName), "suggested": suggested}, changes); err != nil {
				return err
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
