package periods

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrBooksStartOwnerOnly: moving the start removes entries, so only the
// shop's owner does it.
var ErrBooksStartOwnerOnly = errs.New("BOOKS_START_OWNER_ONLY", "only the shop's owner can change the day the books start")

// BooksStart moves the day the books start (repositories.BooksStartRepo).
// Every call runs in the caller's tenant transaction.
type BooksStart interface {
	// LockPosting keeps every posting out until the transaction ends.
	LockPosting(ctx context.Context) error
	// State is what moving the start from from to to (nil: none) would do.
	State(ctx context.Context, from, to *time.Time) (periods.BooksStartState, error)
	SetBooksFrom(ctx context.Context, from *time.Time) error
	// RemoveBefore removes the entries posted from documents dated before
	// from, their posting checks and problems, and the years and VAT
	// periods that ended before it. Callers check State first.
	RemoveBefore(ctx context.Context, from time.Time) error
}

// BooksStartPreview is what moving the start of the books to To would do.
type BooksStartPreview struct {
	From, To *time.Time
	State    periods.BooksStartState
}

func dayOf(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return &d
}

func sameDay(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

func (s *Service) booksStart(ctx context.Context, to *time.Time) (BooksStartPreview, error) {
	out := BooksStartPreview{To: dayOf(to)}
	if out.To != nil {
		if err := periods.CheckBooksStart(*out.To, s.today()); err != nil {
			return out, err
		}
	}
	var err error
	if out.From, err = s.d.Store.BooksFrom(ctx); err != nil || sameDay(out.From, out.To) {
		return out, err
	}
	out.State, err = s.d.Books.State(ctx, out.From, out.To)
	return out, err
}

// PreviewBooksStart is what SetBooksStart would remove, and why it would
// be refused, if so. It changes nothing.
func (s *Service) PreviewBooksStart(ctx context.Context, to *time.Time) (BooksStartPreview, error) {
	var out BooksStartPreview
	err := s.run(ctx, "previewBooksStart", func(ctx context.Context) error {
		var err error
		out, err = s.booksStart(ctx, to)
		return err
	})
	return out, err
}

// SetBooksStart starts the books on to (nil: with the first document).
// Documents dated before it stay as records: their entries are removed
// for good, with the open years and VAT periods that ended before it.
// Moving it back posts them again, in the background.
func (s *Service) SetBooksStart(ctx context.Context, to *time.Time) (Overview, error) {
	switch tenant.RoleFromContext(ctx) {
	case tenant.RoleCustomerOwner, tenant.RoleSuperAdmin:
	default:
		return Overview{}, ErrBooksStartOwnerOnly
	}
	var out Overview
	err := s.run(ctx, "setBooksStart", func(ctx context.Context) error {
		if err := s.d.Store.LockYears(ctx); err != nil {
			return err
		}
		if err := s.d.Books.LockPosting(ctx); err != nil {
			return err
		}
		p, err := s.booksStart(ctx, to)
		if err != nil {
			return err
		}
		if sameDay(p.From, p.To) {
			out, err = s.layOut(ctx)
			return err
		}
		if err := p.State.Check(); err != nil {
			return err
		}
		if p.To != nil && !periods.BooksStartMovesEarlier(p.From, p.To) {
			if err := s.d.Books.RemoveBefore(ctx, *p.To); err != nil {
				return err
			}
		}
		if err := s.d.Books.SetBooksFrom(ctx, p.To); err != nil {
			return err
		}
		if out, err = s.layOut(ctx); err != nil {
			return err
		}
		data := eventrecord.Data{"entries": p.State.Entries, "vat_periods_filed_elsewhere": p.State.VATElsewhere}
		if p.To != nil {
			data["from"] = p.To.Format(time.DateOnly)
		}
		if p.From != nil {
			data["previous"] = p.From.Format(time.DateOnly)
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.BooksStartChanged, tenant.IDFromContext(ctx), data)
	})
	return out, err
}
