package journal

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Years lists the shop's financial years (periods.Store).
type Years interface {
	Years(ctx context.Context) ([]periods.Year, error)
}

// Service runs the journal's use cases, each in its own tenant
// transaction.
type Service struct {
	db     *gorm.DB
	poster *Poster
	store  journal.Store
	reader journal.Reader
	years  Years
	names  Names
}

// Names finds the names customers and suppliers go by
// (repositories.FinancialReportsRepo); an id without a name is unknown.
type Names interface {
	CustomerNames(ctx context.Context, ids []string) (map[string]string, error)
	SupplierNames(ctx context.Context, ids []string) (map[string]string, error)
}

// WithNames lets opening balance lines name a customer or supplier.
func (s *Service) WithNames(n Names) *Service {
	s.names = n
	return s
}

func NewService(db *gorm.DB, poster *Poster, store journal.Store, reader journal.Reader, years Years) *Service {
	return &Service{db: db, poster: poster, store: store, reader: reader, years: years}
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.db, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// CreateManual posts an entry typed in by hand.
func (s *Service) CreateManual(ctx context.Context, date time.Time, description string, lines []journal.Line) (*journal.Entry, error) {
	var out *journal.Entry
	err := s.run(ctx, "createJournalEntry", func(ctx context.Context) error {
		var err error
		out, err = s.poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: date, Description: description, Lines: lines})
		return err
	})
	return out, err
}

// ReverseManual cancels an entry typed in by hand. Opening balances
// change through SetOpening; a document's entries follow the document.
func (s *Service) ReverseManual(ctx context.Context, id string, date time.Time) (*journal.Entry, error) {
	var out *journal.Entry
	err := s.run(ctx, "reverseJournalEntry", func(ctx context.Context) error {
		e, err := s.store.Get(ctx, id)
		if err != nil {
			return err
		}
		if e.Kind != journal.KindManual {
			return journal.ErrNotReversible
		}
		out, err = s.poster.reverse(ctx, e, date)
		return err
	})
	return out, err
}

func (s *Service) Get(ctx context.Context, id string) (*journal.Entry, error) {
	var out *journal.Entry
	err := s.run(ctx, "getJournalEntry", func(ctx context.Context) error {
		var err error
		if out, err = s.store.Get(ctx, id); err != nil {
			return err
		}
		return s.nameParties(ctx, out)
	})
	return out, err
}

func (s *Service) List(ctx context.Context, f journal.Filter) ([]journal.Entry, int, error) {
	var out []journal.Entry
	var total int
	err := s.run(ctx, "listJournalEntries", func(ctx context.Context) error {
		var err error
		out, total, err = s.reader.List(ctx, f)
		return err
	})
	return out, total, err
}

// Opening is the shop's current opening balance entry, or nil.
func (s *Service) Opening(ctx context.Context) (*journal.Entry, error) {
	var out *journal.Entry
	err := s.run(ctx, "getOpeningBalance", func(ctx context.Context) error {
		var err error
		if out, err = s.store.CurrentOpening(ctx); err != nil {
			return err
		}
		return s.nameParties(ctx, out)
	})
	return out, err
}

// SetOpening replaces the opening balance: the current one is reversed
// on its own date and the new one posted. No lines clears it. What
// customers owed and suppliers were owed may be split by party: a line on
// the debtors account names a customer, one on creditors a supplier.
func (s *Service) SetOpening(ctx context.Context, date time.Time, lines []journal.Line) (*journal.Entry, error) {
	var out *journal.Entry
	err := s.run(ctx, "setOpeningBalance", func(ctx context.Context) error {
		if err := s.store.LockOpening(ctx); err != nil {
			return err
		}
		cur, err := s.store.CurrentOpening(ctx)
		if err != nil {
			return err
		}
		lock, err := s.poster.Lock(ctx)
		if err != nil {
			return err
		}
		if len(lines) > 0 {
			// Checked before the current one is reversed, so a bad
			// opening balance leaves the books as they were.
			e, err := journal.NewEntry(tenant.IDFromContext(ctx), journal.Draft{Kind: journal.KindOpening, Date: date, Lines: lines}, time.Time{})
			if err != nil {
				return err
			}
			if err := lock.Check(e.Date, false); err != nil {
				return err
			}
			if err := s.checkParties(ctx, e.Lines); err != nil {
				return err
			}
		}
		if cur != nil {
			// On its own date, or the first open day when that is locked.
			if _, err := s.poster.reverse(ctx, cur, lock.Open(cur.Date)); err != nil {
				return err
			}
		}
		if len(lines) == 0 {
			return nil
		}
		out, err = s.poster.Post(ctx, journal.Draft{Kind: journal.KindOpening, Date: date, Description: "", Lines: lines})
		if err != nil {
			return err
		}
		return s.nameParties(ctx, out)
	})
	return out, err
}

// AccountLines is a page of one account's lines; ErrUnknownAccount when
// the account is not in the shop's chart.
func (s *Service) AccountLines(ctx context.Context, q journal.AccountQuery) (journal.AccountLedger, error) {
	var out journal.AccountLedger
	err := s.run(ctx, "listAccountLines", func(ctx context.Context) error {
		list, err := s.poster.accounts.List(ctx)
		if err != nil {
			return err
		}
		var acc *ledger.Account
		for i := range list {
			if list[i].ID == q.AccountID {
				acc = &list[i]
			}
		}
		if acc == nil {
			return journal.ErrUnknownAccount
		}
		q.YearStart = nil
		if q.From != nil && acc.Type.ProfitAndLoss() {
			ys, err := s.years.Years(ctx)
			if err != nil {
				return err
			}
			if y := periods.YearOf(ys, *q.From); y != nil {
				q.YearStart = &y.Start
			}
		}
		out, err = s.reader.AccountLines(ctx, q)
		return err
	})
	return out, err
}

// TrialBalance lists each account's balance before from, its debits and
// credits from from through to, and its balance after. The
// profit-and-loss accounts start each financial year at zero: what they
// held at the start of from's year -- the result of earlier years not
// closed yet -- counts on the result account instead.
func (s *Service) TrialBalance(ctx context.Context, from, to *time.Time) ([]journal.Balance, error) {
	var out []journal.Balance
	err := s.run(ctx, "trialBalance", func(ctx context.Context) error {
		var yearStart *time.Time
		if from != nil {
			ys, err := s.years.Years(ctx)
			if err != nil {
				return err
			}
			if y := periods.YearOf(ys, *from); y != nil {
				yearStart = &y.Start
			}
		}
		var err error
		out, err = s.reader.TrialBalance(ctx, from, to, yearStart)
		return err
	})
	return out, err
}
