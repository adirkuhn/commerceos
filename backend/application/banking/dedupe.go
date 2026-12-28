package banking

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
)

// WithSources lets imports and live connections recognise transactions
// the account already has from another source (and adopt them instead of
// adding a second row), and lets the shop list and merge rows stored
// twice before.
func (s *Service) WithSources(src banking.SourceRepository) *Service {
	s.sources = src
	s.finder = TransactionFinder{Sources: src}
	return s
}

// WithBalances lets a live connection keep the balance the bank reports,
// and the account page compare it with the account's own.
func (s *Service) WithBalances(b banking.BalanceRepository) *Service {
	s.balances = b
	return s
}

// TransactionFinder finds, for rows of one account about to be stored
// from one source, those the account already has from another (see
// banking.MatchExisting). It reads the account's unclaimed rows of the
// batch's period, widened by banking.MatchDays, once per batch.
type TransactionFinder struct{ Sources banking.SourceRepository }

var _ dedupe.Finder[banking.Transaction] = TransactionFinder{}

func (f TransactionFinder) FindExisting(ctx context.Context, in []banking.Transaction) ([]dedupe.Match, error) {
	if len(in) == 0 {
		return nil, nil
	}
	from, to := in[0].BookingDate, in[0].BookingDate
	for _, t := range in[1:] {
		if t.BookingDate.Before(from) {
			from = t.BookingDate
		}
		if t.BookingDate.After(to) {
			to = t.BookingDate
		}
	}
	existing, err := f.Sources.Unclaimed(ctx, in[0].AccountID, in[0],
		from.AddDate(0, 0, -banking.MatchDays), to.AddDate(0, 0, banking.MatchDays))
	if err != nil {
		return nil, err
	}
	return banking.MatchExisting(in, existing), nil
}

// FindExisting finds, for rows of one account a bookkeeping import is
// about to add (as typed in), those the account already has from a bank
// connection or a statement file and no import took in yet (see
// TransactionFinder): one read for the rows.
func (s *Service) FindExisting(ctx context.Context, in []banking.Transaction) ([]dedupe.Match, error) {
	if s.sources == nil || len(in) == 0 {
		return nil, nil
	}
	var out []dedupe.Match
	err := s.run(ctx, "findBankTransactions", func(ctx context.Context) error {
		var err error
		out, err = s.finder.FindExisting(ctx, in)
		return err
	})
	return out, err
}

// Adopt records that a bookkeeping import took a transaction in as the row
// id the account already had (FindExisting) instead of adding one: the
// import's own link points at it.
func (s *Service) Adopt(ctx context.Context, id string) error {
	return s.run(ctx, "adoptBankTransaction", func(ctx context.Context) error {
		t, err := s.repo.GetTransaction(ctx, id)
		if err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankTransactionAdopted, t.ID, eventrecord.Data{
			"account_id": t.AccountID, "source": banking.AdoptedByBookkeepingImport})
	})
}

// store writes what one statement or reading brought for an account:
// rows the account has under the same key are skipped, rows it has from
// another source are adopted, the rest are added (and returned).
func (s *Service) store(ctx context.Context, imp *banking.Import, ts []banking.Transaction) ([]banking.Transaction, error) {
	if s.sources == nil || len(ts) == 0 {
		return s.repo.AddImported(ctx, imp, ts, nil)
	}
	keys := make([]string, len(ts))
	for i := range ts {
		keys[i] = ts[i].DedupeKey
		switch ts[i].Source {
		case banking.SourceFile:
			ts[i].Format = imp.Format
		case banking.SourceAPI:
			ts[i].Provider = imp.Provider
		}
	}
	known, err := s.sources.KnownKeys(ctx, imp.AccountID, keys)
	if err != nil {
		return nil, err
	}
	fresh := make([]banking.Transaction, 0, len(ts))
	for _, t := range ts {
		if !known[t.DedupeKey] {
			fresh = append(fresh, t)
		}
	}
	matches, err := s.finder.FindExisting(ctx, fresh)
	if err != nil {
		return nil, err
	}
	adopted := make(map[int]string, len(matches))
	for _, m := range matches {
		adopted[m.Index] = m.ID
	}
	var add []banking.Transaction
	var adopt []banking.Adoption
	for i, t := range fresh {
		if id, ok := adopted[i]; ok {
			adopt = append(adopt, banking.Adoption{TransactionID: id, Incoming: t})
		} else {
			add = append(add, t)
		}
	}
	imp.Skipped = len(ts) - len(fresh)
	added, err := s.repo.AddImported(ctx, imp, add, adopt)
	if err != nil {
		return nil, err
	}
	for _, a := range adopt {
		if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionAdopted, a.TransactionID, eventrecord.Data{
			"account_id": imp.AccountID, "source": string(a.Incoming.Source), "import_id": imp.ID}); err != nil {
			return nil, err
		}
	}
	return added, nil
}

// Duplicates lists the account's rows that look like one transaction
// stored from two sources, each with the row a merge would keep.
func (s *Service) Duplicates(ctx context.Context, accountID string) ([]banking.DuplicatePair, error) {
	if s.sources == nil {
		return nil, nil
	}
	var out []banking.DuplicatePair
	err := s.run(ctx, "listBankDuplicates", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		rows, err := s.sources.SuspectRows(ctx, accountID)
		if err != nil {
			return err
		}
		out = banking.SuspectedDuplicates(rows)
		return nil
	})
	return out, err
}

// Merge folds the row duplicateID into keepID: its payments, allocations,
// provider fee, import links and source keys move onto keepID, and it is
// deleted. The journal follows through the events: the deleted row's
// entry is reversed, the kept row is posted again with what it gained.
func (s *Service) Merge(ctx context.Context, keepID, duplicateID string) (*banking.Transaction, error) {
	if s.sources == nil {
		return nil, banking.ErrTransactionNotFound
	}
	var out *banking.Transaction
	err := s.run(ctx, "mergeBankTransactions", func(ctx context.Context) error {
		keep, err := s.repo.GetTransaction(ctx, keepID)
		if err != nil {
			return err
		}
		drop, err := s.repo.GetTransaction(ctx, duplicateID)
		if err != nil {
			return err
		}
		if err := banking.CheckMerge(*keep, *drop); err != nil {
			return err
		}
		if err := s.sources.Merge(ctx, *keep, *drop); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionDeleted, drop.ID, eventrecord.Data{
			"account_id": drop.AccountID, "merged_into": keep.ID}); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionMerged, keep.ID, eventrecord.Data{
			"account_id": keep.AccountID, "merged_id": drop.ID}); err != nil {
			return err
		}
		out, err = s.repo.GetTransaction(ctx, keep.ID)
		return err
	})
	return out, err
}

// BalanceCheck compares the balance the account's bank last reported with
// the account's own on the same day; nil when no bank reported one.
func (s *Service) BalanceCheck(ctx context.Context, accountID string) (*banking.BalanceCheck, error) {
	if s.balances == nil {
		return nil, nil
	}
	var out *banking.BalanceCheck
	err := s.run(ctx, "bankBalanceCheck", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		rep, err := s.balances.ReportedBalance(ctx, accountID)
		if err != nil || rep == nil {
			return err
		}
		own, err := s.balances.StatementBalance(ctx, accountID, rep.On)
		if err != nil {
			return err
		}
		c := banking.NewBalanceCheck(*rep, own)
		out = &c
		return nil
	})
	return out, err
}

// UnusableBalanceTypes are the balance types the account's bank last gave
// when none was booked (#328), for the shop to see why there is no
// balance check; empty when it gave a booked one or no bank reports.
func (s *Service) UnusableBalanceTypes(ctx context.Context, accountID string) ([]string, error) {
	if s.balances == nil {
		return nil, nil
	}
	var out []string
	err := s.run(ctx, "bankUnusableBalance", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		var err error
		out, err = s.balances.UnusableBalanceTypes(ctx, accountID)
		return err
	})
	return out, err
}

// existingFor describes the shop's account an offered bank account would
// be read into, when it already holds transactions.
func (s *Service) existingFor(ctx context.Context, o banking.OfferedAccount, now time.Time) (*banking.ExistingAccount, error) {
	if s.sources == nil || o.IBAN == "" {
		return nil, nil
	}
	iban := bank.NormalizeIBAN(o.IBAN)
	if !bank.ValidIBAN(iban) {
		return nil, nil
	}
	a, err := s.repo.AccountByIBAN(ctx, iban)
	if err != nil || a == nil {
		return nil, err
	}
	span, err := s.sources.Span(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	return banking.Existing(*a, span, now), nil
}
