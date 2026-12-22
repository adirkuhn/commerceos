// Package banking holds the use cases of financial accounts: adding and
// changing accounts, reading statement files into them, typing in
// transactions by hand, and keeping how a bank's own CSV export reads.
package banking

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Upload is a statement file as sent.
type Upload struct {
	Name string
	Data []byte
}

// Preview is what a file looks like before it is imported: its format,
// and for a CSV that is no known format, its first rows to map.
type Preview struct {
	Format    string
	Delimiter string
	Rows      [][]string
	// Mapped says the chosen account already has a mapping.
	Mapped bool
}

// FormatCSV names a CSV read with the shop's own mapping.
const FormatCSV = "csv"

// previewRows bounds the rows a preview shows.
const previewRows = 8

// importsShown bounds an account's import history.
const importsShown = 20

// Service runs the financial account use cases, each in its own tenant
// transaction.
type Service struct {
	db     *gorm.DB
	repo   banking.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
	// shop tells "today" in the shop's timezone; nil means the UTC date.
	shop shopday.Settings

	// Matching; nil until WithMatching.
	match        banking.MatchRepository
	invoices     Invoices
	invoicePays  InvoicePayments
	incoming     Incoming
	incomingPays IncomingPayments
	// Proposed matches; nil until WithProposals.
	proposals banking.ProposalRepository

	// Supplier payment batches; nil until WithBatches.
	batches banking.BatchRepository
	company Company

	// Live bank connections; off until WithFeeds.
	feeds    Feeds
	conns    banking.ConnectionRepository
	settings banking.ConnectionSettingsRepository
	notifier Notifier

	// Recognising rows stored from another source; off until WithSources.
	sources banking.SourceRepository
	finder  dedupe.Finder[banking.Transaction]
	// Bank-reported balances; off until WithBalances.
	balances banking.BalanceRepository
	// Provider payouts; off until WithPayouts.
	payouts      banking.PayoutRepository
	payoutFinder dedupe.Finder[banking.ProviderPayout]
	// Booking payouts as they are read; off until WithPayoutBooking.
	payoutBooking banking.PayoutBookingRepository
	locks         PeriodLocks
	// Searching a document's payment; off until WithPaymentSearch.
	paymentFinder banking.PaymentFinder
}

func NewService(db *gorm.DB, repo banking.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: time.Now}
}

// WithShop lets the service tell the shop's own date, so a transaction or
// payment dated "today" in the shop's timezone is not refused as future.
func (s *Service) WithShop(shop shopday.Settings) *Service {
	s.shop = shop
	return s
}

// today is the shop's calendar date (see shopday).
func (s *Service) today(ctx context.Context) (time.Time, error) {
	return shopday.Today(ctx, s.shop, s.now())
}

// WithClock sets what "now" is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.db, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

func (s *Service) ListAccounts(ctx context.Context) ([]banking.Summary, error) {
	var out []banking.Summary
	err := s.run(ctx, "listBankAccounts", func(ctx context.Context) error {
		var err error
		out, err = s.repo.ListAccounts(ctx)
		return err
	})
	return out, err
}

func (s *Service) GetAccount(ctx context.Context, id string) (*banking.Summary, error) {
	var out *banking.Summary
	err := s.run(ctx, "getBankAccount", func(ctx context.Context) error {
		var err error
		out, err = s.repo.GetAccount(ctx, id)
		return err
	})
	return out, err
}

func (s *Service) CreateAccount(ctx context.Context, in banking.AccountInput) (*banking.Summary, error) {
	var out *banking.Summary
	err := s.run(ctx, "createBankAccount", func(ctx context.Context) error {
		a, err := banking.NewAccount(tenant.IDFromContext(ctx), in, s.now().UTC())
		if err != nil {
			return err
		}
		if err := s.ibanFree(ctx, a.IBAN, ""); err != nil {
			return err
		}
		if err := s.repo.CreateAccount(ctx, a); err != nil {
			return err
		}
		if err := s.repo.LinkLedger(ctx, a); err != nil {
			return err
		}
		if out, err = s.repo.GetAccount(ctx, a.ID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankAccountCreated, a.ID, eventrecord.Data{"kind": string(a.Kind), "currency": a.Currency})
	})
	return out, err
}

func (s *Service) ibanFree(ctx context.Context, iban, self string) error {
	if iban == "" {
		return nil
	}
	other, err := s.repo.AccountByIBAN(ctx, iban)
	if err != nil {
		return err
	}
	if other != nil && other.ID != self {
		return banking.ErrIBANTaken
	}
	return nil
}

func (s *Service) UpdateAccount(ctx context.Context, id string, in banking.AccountInput) (*banking.Summary, error) {
	var out *banking.Summary
	err := s.run(ctx, "updateBankAccount", func(ctx context.Context) error {
		cur, err := s.repo.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		a := cur.Account
		today, err := s.today(ctx)
		if err != nil {
			return err
		}
		if err := a.Revise(in, cur.Transactions > 0, today); err != nil {
			return err
		}
		if err := s.ibanFree(ctx, a.IBAN, a.ID); err != nil {
			return err
		}
		if err := s.repo.UpdateAccount(ctx, &a); err != nil {
			return err
		}
		if err := s.repo.LinkLedger(ctx, &a); err != nil {
			return err
		}
		if out, err = s.repo.GetAccount(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankAccountUpdated, id, eventrecord.Data{"kind": string(a.Kind), "active": a.Active})
	})
	return out, err
}

func (s *Service) DeleteAccount(ctx context.Context, id string) error {
	return s.run(ctx, "deleteBankAccount", func(ctx context.Context) error {
		cur, err := s.repo.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		if cur.Transactions > 0 {
			return banking.ErrHasTransactions
		}
		booked, err := s.repo.HasBookings(ctx, id)
		if err != nil {
			return err
		}
		if booked {
			return banking.ErrHasBookings
		}
		if err := s.repo.DeleteAccount(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankAccountDeleted, id, eventrecord.Data{"kind": string(cur.Kind)})
	})
}

func (s *Service) ListTransactions(ctx context.Context, f banking.Filter) ([]banking.Transaction, int, error) {
	var out []banking.Transaction
	var total int
	err := s.run(ctx, "listBankTransactions", func(ctx context.Context) error {
		var err error
		out, total, err = s.repo.ListTransactions(ctx, f)
		return err
	})
	return out, total, err
}

func (s *Service) GetTransaction(ctx context.Context, id string) (*banking.Transaction, error) {
	var out *banking.Transaction
	err := s.run(ctx, "getBankTransaction", func(ctx context.Context) error {
		var err error
		out, err = s.repo.GetTransaction(ctx, id)
		return err
	})
	return out, err
}

func (s *Service) CreateTransaction(ctx context.Context, accountID string, in banking.TransactionInput) (*banking.Transaction, error) {
	var out *banking.Transaction
	err := s.run(ctx, "createBankTransaction", func(ctx context.Context) error {
		a, err := s.repo.GetAccount(ctx, accountID)
		if err != nil {
			return err
		}
		today, err := s.today(ctx)
		if err != nil {
			return err
		}
		t, err := banking.NewManual(a.Account, in, today)
		if err != nil {
			return err
		}
		if err := s.repo.CreateTransaction(ctx, t); err != nil {
			return err
		}
		out = t
		if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionCreated, t.ID, txData(t)); err != nil {
			return err
		}
		return s.matchNew(ctx, a.Account, []banking.Transaction{*t})
	})
	return out, err
}

func txData(t *banking.Transaction) eventrecord.Data {
	return eventrecord.Data{"account_id": t.AccountID, "amount_minor_units": t.AmountMinor, "booking_date": t.BookingDate.Format(time.DateOnly)}
}

func (s *Service) UpdateTransaction(ctx context.Context, id string, in banking.TransactionInput) (*banking.Transaction, error) {
	var out *banking.Transaction
	err := s.run(ctx, "updateBankTransaction", func(ctx context.Context) error {
		t, err := s.repo.GetTransaction(ctx, id)
		if err != nil {
			return err
		}
		if err := t.CheckChange(); err != nil {
			return err
		}
		today, err := s.today(ctx)
		if err != nil {
			return err
		}
		if err := t.Revise(in, today); err != nil {
			return err
		}
		if err := s.repo.UpdateTransaction(ctx, t); err != nil {
			return err
		}
		out = t
		return eventrecord.Record(ctx, s.outbox, events.BankTransactionUpdated, id, txData(t))
	})
	return out, err
}

func (s *Service) DeleteTransaction(ctx context.Context, id string) error {
	return s.run(ctx, "deleteBankTransaction", func(ctx context.Context) error {
		t, err := s.repo.GetTransaction(ctx, id)
		if err != nil {
			return err
		}
		if err := t.CanDelete(); err != nil {
			return err
		}
		if err := t.CheckChange(); err != nil {
			return err
		}
		if err := s.repo.DeleteTransaction(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankTransactionDeleted, id, eventrecord.Data{"account_id": t.AccountID})
	})
}

// checkFile refuses a file that is too large or is not text (a statement
// is XML, MT940 text or CSV).
func checkFile(data []byte) error {
	if len(data) > bankfile.MaxSize {
		return banking.ErrFileTooLarge
	}
	if len(data) == 0 || bytes.IndexByte(data, 0) >= 0 {
		return banking.ErrUnreadableFile
	}
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "text/") && !strings.Contains(ct, "xml") {
		return banking.ErrUnreadableFile
	}
	return nil
}

// Preview reads a file without importing it. accountID, when given, says
// whether that account already knows how its CSV reads.
func (s *Service) Preview(ctx context.Context, data []byte, accountID string) (*Preview, error) {
	if err := checkFile(data); err != nil {
		return nil, err
	}
	if bankfile.IsPayoutReport(data) {
		return &Preview{Format: string(bankfile.StripePayouts)}, nil
	}
	_, format, err := bankfile.Parse(data)
	switch {
	case err == nil:
		return &Preview{Format: string(format)}, nil
	case !errors.Is(err, bankfile.ErrUnknownFormat):
		return nil, banking.ErrUnreadableFile
	}
	sep, rows, err := bankfile.PreviewCSV(data, previewRows)
	if err != nil {
		return nil, banking.ErrUnreadableFile
	}
	p := &Preview{Format: FormatCSV, Delimiter: string(sep), Rows: rows}
	if accountID != "" {
		err := s.run(ctx, "previewBankFile", func(ctx context.Context) error {
			m, err := s.repo.Mapping(ctx, accountID)
			p.Mapped = m != nil
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// statement is a file's rows for one account.
type statement struct {
	iban     string
	currency string
	entries  []bankfile.Entry
}

func (s *Service) read(ctx context.Context, data []byte, accountID string) ([]statement, string, error) {
	stmts, format, err := bankfile.Parse(data)
	if err == nil {
		out := make([]statement, len(stmts))
		for i, st := range stmts {
			out[i] = statement{iban: bank.NormalizeIBAN(st.Account), currency: st.Currency, entries: st.Entries}
		}
		return out, string(format), nil
	}
	if !errors.Is(err, bankfile.ErrUnknownFormat) {
		return nil, "", banking.ErrUnreadableFile
	}
	if bankfile.IsPayoutReport(data) {
		return nil, "", banking.ErrIsPayoutReport
	}
	if accountID == "" {
		return nil, "", banking.ErrNoMapping
	}
	m, err := s.repo.Mapping(ctx, accountID)
	if err != nil {
		return nil, "", err
	}
	if m == nil {
		return nil, "", banking.ErrNoMapping
	}
	if m.Payout != nil {
		// The account's CSVs are payout reports (see ImportPayouts).
		return nil, "", banking.ErrIsPayoutReport
	}
	entries, err := bankfile.ParseMapped(data, *m)
	var row *bankfile.RowError
	switch {
	case errors.As(err, &row):
		return nil, "", fmt.Errorf("%w: %s", banking.ErrRowUnreadable, row.Error())
	case err != nil:
		return nil, "", banking.ErrUnreadableFile
	}
	return []statement{{entries: entries}}, FormatCSV, nil
}

// Import reads a statement file into the account it names (by IBAN), or
// into accountID when given. Rows already on the account are skipped.
func (s *Service) Import(ctx context.Context, file Upload, accountID string) ([]banking.Import, error) {
	return s.ImportWithMapping(ctx, file, accountID, nil)
}

// ImportWithMapping is Import with, when mapping is given, the column
// mapping of accountID's CSV exports, saved in the same transaction before
// the file is read with it (#231): importing a CSV and mapping its columns
// is one call under one rule, and changes only the mapping of the account
// imported into.
func (s *Service) ImportWithMapping(ctx context.Context, file Upload, accountID string, mapping *bankfile.CSVMapping) ([]banking.Import, error) {
	if err := checkFile(file.Data); err != nil {
		return nil, err
	}
	if mapping != nil {
		if accountID == "" {
			return nil, banking.ErrNoAccountForFile
		}
		if err := mapping.Validate(); err != nil {
			return nil, banking.ErrInvalidMapping
		}
	}
	var out []banking.Import
	err := s.run(ctx, "importBankStatement", func(ctx context.Context) error {
		if mapping != nil {
			if err := s.saveMapping(ctx, accountID, *mapping); err != nil {
				return err
			}
		}
		stmts, format, err := s.read(ctx, file.Data, accountID)
		if err != nil {
			return err
		}
		accounts, rows, err := s.resolve(ctx, stmts, accountID)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		var by *string
		if u := tenant.UserIDFromContext(ctx); u != "" {
			by = &u
		}
		for _, a := range accounts {
			ts := banking.FromEntries(a, rows[a.ID], now)
			imp := &banking.Import{TenantID: a.TenantID, AccountID: a.ID, Format: format, FileName: clipName(file.Name), CreatedBy: by, CreatedAt: now}
			added, err := s.store(ctx, imp, ts)
			if err != nil {
				return err
			}
			if err := s.matchNew(ctx, a, added); err != nil {
				return err
			}
			if err := s.repo.LinkLedger(ctx, &a); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, s.outbox, events.BankStatementImported, imp.ID, eventrecord.Data{
				"account_id": a.ID, "format": format, "added": imp.Added, "skipped": imp.Skipped, "adopted": imp.Adopted,
			}); err != nil {
				return err
			}
			out = append(out, *imp)
		}
		return nil
	})
	return out, err
}

// resolve finds each statement's account and checks its currency; the
// accounts come back in the order the file names them.
func (s *Service) resolve(ctx context.Context, stmts []statement, accountID string) ([]banking.Account, map[string][]bankfile.Entry, error) {
	var chosen *banking.Account
	if accountID != "" {
		a, err := s.repo.GetAccount(ctx, accountID)
		if err != nil {
			return nil, nil, err
		}
		chosen = &a.Account
	}
	var accounts []banking.Account
	rows := map[string][]bankfile.Entry{}
	count := 0
	for _, st := range stmts {
		if len(st.entries) == 0 {
			continue
		}
		var a *banking.Account
		switch {
		case chosen != nil:
			if st.iban != "" && chosen.IBAN != "" && st.iban != chosen.IBAN {
				return nil, nil, banking.ErrAccountMismatch
			}
			a = chosen
		case st.iban != "":
			found, err := s.repo.AccountByIBAN(ctx, st.iban)
			if err != nil {
				return nil, nil, err
			}
			a = found
		}
		if a == nil {
			return nil, nil, banking.ErrNoAccountForFile
		}
		if !a.Active {
			return nil, nil, banking.ErrInactive
		}
		if st.currency != "" && st.currency != a.Currency {
			return nil, nil, banking.ErrCurrencyMismatch
		}
		for _, e := range st.entries {
			if e.Currency != "" && e.Currency != a.Currency {
				return nil, nil, banking.ErrCurrencyMismatch
			}
		}
		if _, seen := rows[a.ID]; !seen {
			accounts = append(accounts, *a)
		}
		rows[a.ID] = append(rows[a.ID], st.entries...)
		count += len(st.entries)
	}
	if count == 0 {
		return nil, nil, banking.ErrNothingToImport
	}
	return accounts, rows, nil
}

func clipName(name string) string {
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 200 {
		return string(r[:200])
	}
	return name
}

func (s *Service) ListImports(ctx context.Context, accountID string) ([]banking.Import, error) {
	var out []banking.Import
	err := s.run(ctx, "listBankImports", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		var err error
		out, err = s.repo.ListImports(ctx, accountID, importsShown)
		return err
	})
	return out, err
}

// UndoImport removes an import and the transactions it brought in, as
// long as none of them is dealt with yet.
func (s *Service) UndoImport(ctx context.Context, id string) error {
	return s.run(ctx, "undoBankImport", func(ctx context.Context) error {
		imp, err := s.repo.GetImport(ctx, id)
		if err != nil {
			return err
		}
		payouts, err := s.payoutsOfImport(ctx, id)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteImport(ctx, id); err != nil {
			return err
		}
		for _, p := range payouts {
			if err := eventrecord.Record(ctx, s.outbox, events.BankProviderPayoutDeleted, p, eventrecord.Data{"account_id": imp.AccountID, "import_id": id}); err != nil {
				return err
			}
		}
		return eventrecord.Record(ctx, s.outbox, events.BankImportDeleted, id, eventrecord.Data{"account_id": imp.AccountID, "removed": imp.Added})
	})
}

func (s *Service) Mapping(ctx context.Context, accountID string) (*bankfile.CSVMapping, error) {
	var out *bankfile.CSVMapping
	err := s.run(ctx, "getBankCSVMapping", func(ctx context.Context) error {
		if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
			return err
		}
		var err error
		out, err = s.repo.Mapping(ctx, accountID)
		return err
	})
	return out, err
}

func (s *Service) SaveMapping(ctx context.Context, accountID string, m bankfile.CSVMapping) error {
	if err := m.Validate(); err != nil {
		return banking.ErrInvalidMapping
	}
	return s.run(ctx, "saveBankCSVMapping", func(ctx context.Context) error { return s.saveMapping(ctx, accountID, m) })
}

// saveMapping stores a valid mapping on the account, in ctx's transaction.
func (s *Service) saveMapping(ctx context.Context, accountID string, m bankfile.CSVMapping) error {
	if _, err := s.repo.GetAccount(ctx, accountID); err != nil {
		return err
	}
	if err := s.repo.SaveMapping(ctx, accountID, m); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankCSVMappingUpdated, accountID, eventrecord.Data{"format": FormatCSV})
}
