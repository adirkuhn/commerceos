package banking_test

import (
	"context"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 40; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// memRepo keeps accounts and transactions in memory.
type memRepo struct {
	accounts map[string]banking.Account
	txs      map[string]banking.Transaction
	imports  []banking.Import
	mappings map[string]bankfile.CSVMapping
	linked   int
	seq      int
	sources  map[string]memSource
	merged   [][2]string
	reported map[string]banking.ReportedBalance
	unusable map[string][]string
	// booked: accounts whose own ledger account has journal lines.
	booked map[string]bool
}

func newMemRepo() *memRepo {
	return &memRepo{accounts: map[string]banking.Account{}, txs: map[string]banking.Transaction{}, mappings: map[string]bankfile.CSVMapping{},
		sources: map[string]memSource{}, reported: map[string]banking.ReportedBalance{}, unusable: map[string][]string{}, booked: map[string]bool{}}
}

func (m *memRepo) next(p string) string { m.seq++; return fmt.Sprintf("%s-%d", p, m.seq) }

func (m *memRepo) summary(a banking.Account) banking.Summary {
	s := banking.Summary{Account: a, BalanceMinor: a.OpeningBalanceMinor}
	for _, t := range m.txs {
		if t.AccountID == a.ID {
			s.BalanceMinor += t.AmountMinor
			s.Transactions++
		}
	}
	return s
}

func (m *memRepo) ListAccounts(context.Context) ([]banking.Summary, error) {
	var out []banking.Summary
	for _, a := range m.accounts {
		out = append(out, m.summary(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memRepo) GetAccount(_ context.Context, id string) (*banking.Summary, error) {
	a, ok := m.accounts[id]
	if !ok {
		return nil, banking.ErrNotFound
	}
	s := m.summary(a)
	return &s, nil
}

func (m *memRepo) AccountByIBAN(_ context.Context, iban string) (*banking.Account, error) {
	for _, a := range m.accounts {
		if a.IBAN == iban && iban != "" {
			return &a, nil
		}
	}
	return nil, nil
}

func (m *memRepo) CreateAccount(_ context.Context, a *banking.Account) error {
	a.ID = m.next("acc")
	m.accounts[a.ID] = *a
	return nil
}

func (m *memRepo) UpdateAccount(_ context.Context, a *banking.Account) error {
	m.accounts[a.ID] = *a
	return nil
}

func (m *memRepo) DeleteAccount(_ context.Context, id string) error {
	delete(m.accounts, id)
	return nil
}

func (m *memRepo) HasBookings(_ context.Context, id string) (bool, error) {
	return m.booked[id], nil
}

func (m *memRepo) LinkLedger(_ context.Context, a *banking.Account) error {
	m.linked++
	return nil
}

func (m *memRepo) ListTransactions(_ context.Context, f banking.Filter) ([]banking.Transaction, int, error) {
	var out []banking.Transaction
	for _, t := range m.txs {
		if f.AccountID == "" || t.AccountID == f.AccountID {
			out = append(out, t)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) GetTransaction(_ context.Context, id string) (*banking.Transaction, error) {
	t, ok := m.txs[id]
	if !ok {
		return nil, banking.ErrTransactionNotFound
	}
	return &t, nil
}

func (m *memRepo) CreateTransaction(_ context.Context, t *banking.Transaction) error {
	t.ID = m.next("tx")
	m.txs[t.ID] = *t
	return nil
}

func (m *memRepo) UpdateTransaction(_ context.Context, t *banking.Transaction) error {
	m.txs[t.ID] = *t
	return nil
}

func (m *memRepo) DeleteTransaction(_ context.Context, id string) error {
	delete(m.txs, id)
	return nil
}

func (m *memRepo) AddImported(_ context.Context, imp *banking.Import, ts []banking.Transaction, adopt []banking.Adoption) ([]banking.Transaction, error) {
	imp.ID = m.next("imp")
	keys := map[string]bool{}
	for _, t := range m.txs {
		keys[t.AccountID+t.DedupeKey] = true
	}
	var added []banking.Transaction
	for _, t := range ts {
		if keys[t.AccountID+t.DedupeKey] {
			continue
		}
		t.ID, t.ImportID = m.next("tx"), &imp.ID
		m.txs[t.ID] = t
		added = append(added, t)
	}
	for _, a := range adopt {
		m.sources[a.Incoming.AccountID+a.Incoming.DedupeKey] = memSource{tx: a.TransactionID, source: a.Incoming.Source}
		if t := m.txs[a.TransactionID]; t.BankReference == "" {
			t.BankReference = a.Incoming.BankReference
			m.txs[a.TransactionID] = t
		}
	}
	imp.Added, imp.Adopted = len(added), len(adopt)
	imp.Skipped += len(ts) - len(added)
	m.imports = append(m.imports, *imp)
	return added, nil
}

// memSource is a key a source gave a row it adopted.
type memSource struct {
	tx     string
	source banking.Source
}

func (m *memRepo) KnownKeys(_ context.Context, accountID string, keys []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range keys {
		if _, ok := m.sources[accountID+k]; ok {
			out[k] = true
		}
		for _, t := range m.txs {
			if t.AccountID == accountID && t.DedupeKey == k && k != "" {
				out[k] = true
			}
		}
	}
	return out, nil
}

func (m *memRepo) Unclaimed(_ context.Context, accountID string, feed banking.Transaction, from, to time.Time) ([]banking.Transaction, error) {
	source := feed.Source
	var out []banking.Transaction
	for _, t := range m.txs {
		if t.AccountID != accountID || banking.SameFeed(t, feed) || t.PayoutOf != nil || t.BookingDate.Before(from) || t.BookingDate.After(to) {
			continue
		}
		claimed := false
		for _, s := range m.sources {
			if s.tx == t.ID && s.source == source {
				claimed = true
			}
		}
		if !claimed {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memRepo) SuspectRows(_ context.Context, accountID string) ([]banking.Transaction, error) {
	var out []banking.Transaction
	for _, t := range m.txs {
		if t.AccountID == accountID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memRepo) Merge(_ context.Context, keep, drop banking.Transaction) error {
	m.merged = append(m.merged, [2]string{keep.ID, drop.ID})
	k := m.txs[keep.ID]
	k.LinkedMinor += drop.LinkedMinor
	m.txs[keep.ID] = k
	delete(m.txs, drop.ID)
	if drop.DedupeKey != "" {
		m.sources[drop.AccountID+drop.DedupeKey] = memSource{tx: keep.ID, source: drop.Source}
	}
	return nil
}

func (m *memRepo) Span(_ context.Context, accountID string) (banking.Span, error) {
	var s banking.Span
	for _, t := range m.txs {
		if t.AccountID != accountID {
			continue
		}
		d := t.BookingDate
		if s.First == nil || d.Before(*s.First) {
			s.First = &d
		}
		if s.Last == nil || d.After(*s.Last) {
			s.Last = &d
		}
		s.Count++
	}
	return s, nil
}

func (m *memRepo) SaveReportedBalance(_ context.Context, accountID string, b banking.ReportedBalance) error {
	m.reported[accountID] = b
	delete(m.unusable, accountID)
	return nil
}

func (m *memRepo) SaveUnusableBalance(_ context.Context, accountID string, types []string) error {
	delete(m.reported, accountID)
	m.unusable[accountID] = types
	return nil
}

func (m *memRepo) UnusableBalanceTypes(_ context.Context, accountID string) ([]string, error) {
	return m.unusable[accountID], nil
}

func (m *memRepo) ReportedBalance(_ context.Context, accountID string) (*banking.ReportedBalance, error) {
	if b, ok := m.reported[accountID]; ok {
		return &b, nil
	}
	return nil, nil
}

func (m *memRepo) StatementBalance(_ context.Context, accountID string, on time.Time) (int64, error) {
	sum := m.accounts[accountID].OpeningBalanceMinor
	for _, t := range m.txs {
		if t.AccountID == accountID && !t.BookingDate.After(on) {
			sum += t.AmountMinor
		}
	}
	return sum, nil
}

func (m *memRepo) ListImports(_ context.Context, accountID string, _ int) ([]banking.Import, error) {
	var out []banking.Import
	for _, i := range m.imports {
		if i.AccountID == accountID {
			out = append(out, i)
		}
	}
	return out, nil
}

func (m *memRepo) GetImport(_ context.Context, id string) (*banking.Import, error) {
	for _, i := range m.imports {
		if i.ID == id {
			return &i, nil
		}
	}
	return nil, banking.ErrImportNotFound
}

func (m *memRepo) DeleteImport(_ context.Context, id string) error {
	for _, t := range m.txs {
		if t.ImportID != nil && *t.ImportID == id && t.LinkedMinor != 0 {
			return banking.ErrImportInUse
		}
	}
	for k, t := range m.txs {
		if t.ImportID != nil && *t.ImportID == id {
			delete(m.txs, k)
		}
	}
	return nil
}

func (m *memRepo) Mapping(_ context.Context, accountID string) (*bankfile.CSVMapping, error) {
	if c, ok := m.mappings[accountID]; ok {
		return &c, nil
	}
	return nil, nil
}

func (m *memRepo) SaveMapping(_ context.Context, accountID string, c bankfile.CSVMapping) error {
	m.mappings[accountID] = c
	return nil
}

type deps struct {
	repo   *memRepo
	outbox *eventrecordtest.Outbox
}

func setup(t *testing.T) (*bankingapp.Service, deps) {
	d := deps{repo: newMemRepo(), outbox: &eventrecordtest.Outbox{}}
	return bankingapp.NewService(mockDB(t), d.repo, d.outbox).WithClock(func() time.Time { return now }).WithSources(d.repo).WithBalances(d.repo), d
}

func mainAccount() banking.AccountInput {
	return banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../domain/bankfile/testdata/" + name)
	require.NoError(t, err)
	return data
}

func TestCreateAccount_LinksTheLedgerAndRecordsNoIBAN(t *testing.T) {
	svc, d := setup(t)

	a, err := svc.CreateAccount(shopCtx(), mainAccount())

	require.NoError(t, err)
	assert.Equal(t, "NL91ABNA0417164300", a.IBAN)
	assert.Equal(t, 1, d.repo.linked)
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "bank.account.created", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "NL91")

	_, err = svc.CreateAccount(shopCtx(), mainAccount())
	assert.ErrorIs(t, err, banking.ErrIBANTaken)
}

func TestImport_CAMTFindsTheAccountByIBANAndSkipsRowsOnTheSecondRead(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)

	first, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "statement.xml", Data: fixture(t, "camt053.xml")}, "")
	require.NoError(t, err)
	require.Len(t, first, 1)
	assert.Equal(t, a.ID, first[0].AccountID)
	assert.Equal(t, "camt", first[0].Format)
	assert.Positive(t, first[0].Added)
	assert.Zero(t, first[0].Skipped)

	again, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "statement.xml", Data: fixture(t, "camt053.xml")}, "")
	require.NoError(t, err)
	assert.Zero(t, again[0].Added)
	assert.Equal(t, first[0].Added, again[0].Skipped)

	subjects := d.outbox.Subjects()
	assert.Contains(t, subjects, "bank.statement.imported")
	for _, e := range d.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "statement.xml", "no file names in events")
		assert.NotContains(t, fmt.Sprint(e.Payload), "Example Client")
	}
}

func TestImport_Refused(t *testing.T) {
	svc, _ := setup(t)
	_, err := svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, "")
	assert.ErrorIs(t, err, banking.ErrNoAccountForFile, "no account with the file's IBAN")

	other, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Other", Kind: banking.KindBank, IBAN: "NL20INGB0001234567", Currency: "EUR", Active: true})
	require.NoError(t, err)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, other.ID)
	assert.ErrorIs(t, err, banking.ErrAccountMismatch)

	usd, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Dollars", Kind: banking.KindCard, Currency: "USD", Active: true})
	require.NoError(t, err)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, usd.ID)
	assert.ErrorIs(t, err, banking.ErrCurrencyMismatch)

	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: []byte("%PDF-1.4\n\x00\x01")}, "")
	assert.ErrorIs(t, err, banking.ErrUnreadableFile)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: make([]byte, bankfile.MaxSize+1)}, "")
	assert.ErrorIs(t, err, banking.ErrFileTooLarge)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: []byte("a;b\n1;2\n")}, "")
	assert.ErrorIs(t, err, banking.ErrNoMapping)
}

func TestImport_MappedCSV(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)
	csv := []byte("Datum;Omschrijving;Bedrag\n01-11-2026;Example Client B.V.;12,50\n02-11-2026;Coffee;-3,00\n")

	p, err := svc.Preview(shopCtx(), csv, a.ID)
	require.NoError(t, err)
	assert.Equal(t, "csv", p.Format)
	assert.Equal(t, ";", p.Delimiter)
	assert.False(t, p.Mapped)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: csv}, a.ID)
	assert.ErrorIs(t, err, banking.ErrNoMapping)

	two, one := 2, 1
	bad := bankfile.CSVMapping{Delimiter: ';', DateFormat: "dd-mm-yyyy"}
	assert.ErrorIs(t, svc.SaveMapping(shopCtx(), a.ID, bad), banking.ErrInvalidMapping)
	m := bankfile.CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "dd-mm-yyyy", SkipRows: 1, Date: 0, Description: &one, Amount: &two}
	require.NoError(t, svc.SaveMapping(shopCtx(), a.ID, m))

	got, err := svc.Import(shopCtx(), bankingapp.Upload{Data: csv}, a.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got[0].Added)
	assert.Equal(t, "csv", got[0].Format)
	s, err := svc.GetAccount(shopCtx(), a.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(950), s.BalanceMinor)
	assert.Len(t, d.repo.imports, 1)

	broken := []byte("Datum;Omschrijving;Bedrag\nyesterday;x;1\n")
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: broken}, a.ID)
	assert.ErrorIs(t, err, banking.ErrRowUnreadable)
	assert.Contains(t, err.Error(), "row 2")
}

// #231: an import carries its CSV's column mapping for the account it goes
// into, and saves it with the import -- one call, one rule ("import
// statements"), no change to another account's mapping. The mapping still
// raises its own event.
func TestImport_SavesTheMappingItCarries(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)
	csv := []byte("Datum;Omschrijving;Bedrag\n01-11-2026;Example Client B.V.;12,50\n02-11-2026;Coffee;-3,00\n")
	two, one := 2, 1
	m := bankfile.CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "dd-mm-yyyy", SkipRows: 1, Date: 0, Description: &one, Amount: &two}

	_, err = svc.ImportWithMapping(shopCtx(), bankingapp.Upload{Data: csv}, "", &m)
	assert.ErrorIs(t, err, banking.ErrNoAccountForFile, "a mapping belongs to the account chosen")
	_, err = svc.ImportWithMapping(shopCtx(), bankingapp.Upload{Data: csv}, a.ID, &bankfile.CSVMapping{Delimiter: ';', DateFormat: "dd-mm-yyyy"})
	assert.ErrorIs(t, err, banking.ErrInvalidMapping)
	assert.Empty(t, d.repo.mappings)

	got, err := svc.ImportWithMapping(shopCtx(), bankingapp.Upload{Data: csv}, a.ID, &m)
	require.NoError(t, err)
	assert.Equal(t, 2, got[0].Added)
	assert.Equal(t, m, d.repo.mappings[a.ID], "saved for the next import")
	assert.Contains(t, d.outbox.Subjects(), events.BankCSVMappingUpdated.Subject)
	assert.Contains(t, d.outbox.Subjects(), events.BankStatementImported.Subject)

	// Without one, the saved mapping reads the next file.
	more := []byte("Datum;Omschrijving;Bedrag\n03-11-2026;Tea;-2,00\n")
	got, err = svc.ImportWithMapping(shopCtx(), bankingapp.Upload{Data: more}, a.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, got[0].Added)
}

func TestManualTransactions(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)

	tx, err := svc.CreateTransaction(shopCtx(), a.ID, banking.TransactionInput{BookingDate: now, AmountMinor: -300, Description: "milk"})
	require.NoError(t, err)
	got, err := svc.UpdateTransaction(shopCtx(), tx.ID, banking.TransactionInput{BookingDate: now, AmountMinor: -350, Description: "milk and sugar"})
	require.NoError(t, err)
	assert.Equal(t, int64(-350), got.AmountMinor)

	err = svc.DeleteAccount(shopCtx(), a.ID)
	assert.ErrorIs(t, err, banking.ErrHasTransactions)
	require.NoError(t, svc.DeleteTransaction(shopCtx(), tx.ID))
	require.NoError(t, svc.DeleteAccount(shopCtx(), a.ID))

	for _, e := range d.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "milk")
	}
}

func TestDeleteAccount_RefusesAnAccountWithBookings(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	d.repo.booked[a.ID] = true

	err = svc.DeleteAccount(shopCtx(), a.ID)

	assert.ErrorIs(t, err, banking.ErrHasBookings)
	_, ok := d.repo.accounts[a.ID]
	assert.True(t, ok, "the account stays")
	for _, e := range d.outbox.Events {
		assert.NotEqual(t, events.BankAccountDeleted.Subject, e.Subject)
	}
}

func TestDeleteAccount_DeletesAnAccountWithoutBookings(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)

	require.NoError(t, svc.DeleteAccount(shopCtx(), a.ID))

	_, ok := d.repo.accounts[a.ID]
	assert.False(t, ok)
}

func TestImportedTransactionsAreNotChangedByHand(t *testing.T) {
	svc, d := setup(t)
	_, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	_, err = svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, "")
	require.NoError(t, err)
	var id string
	for k := range d.repo.txs {
		id = k
	}
	_, err = svc.UpdateTransaction(shopCtx(), id, banking.TransactionInput{BookingDate: now, AmountMinor: 1})
	assert.ErrorIs(t, err, banking.ErrNotManual)
	assert.ErrorIs(t, svc.DeleteTransaction(shopCtx(), id), banking.ErrNotManual)
}

func TestUpdateAccount_CurrencyLockedOnceUsed(t *testing.T) {
	svc, _ := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)
	_, err = svc.CreateTransaction(shopCtx(), a.ID, banking.TransactionInput{BookingDate: now, AmountMinor: 100})
	require.NoError(t, err)

	_, err = svc.UpdateAccount(shopCtx(), a.ID, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "USD", Active: true})
	assert.ErrorIs(t, err, banking.ErrCurrencyLocked)
	got, err := svc.UpdateAccount(shopCtx(), a.ID, banking.AccountInput{Name: "Front till", Kind: banking.KindCash, Currency: "EUR", Active: false})
	require.NoError(t, err)
	assert.Equal(t, "Front till", got.Name)
	assert.Equal(t, int64(100), got.BalanceMinor)
}

func TestUndoImport_RemovesItsTransactionsUnlessDealtWith(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), mainAccount())
	require.NoError(t, err)
	imps, err := svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, "")
	require.NoError(t, err)

	require.NoError(t, svc.UndoImport(shopCtx(), imps[0].ID))
	s, err := svc.GetAccount(shopCtx(), a.ID)
	require.NoError(t, err)
	assert.Zero(t, s.Transactions)
	assert.Contains(t, d.outbox.Subjects(), "bank.import.deleted")

	imps, err = svc.Import(shopCtx(), bankingapp.Upload{Data: fixture(t, "camt053.xml")}, "")
	require.NoError(t, err)
	assert.Positive(t, imps[0].Added, "an undone import can be read again")
	for k, tx := range d.repo.txs {
		tx.LinkedMinor = tx.AmountMinor
		d.repo.txs[k] = tx
		break
	}
	assert.ErrorIs(t, svc.UndoImport(shopCtx(), imps[0].ID), banking.ErrImportInUse)
	assert.ErrorIs(t, svc.UndoImport(shopCtx(), "nope"), banking.ErrImportNotFound)
}

type tzShop struct{ tz string }

func (s tzShop) Get(context.Context) (*settings.TenantSettings, error) {
	return &settings.TenantSettings{Timezone: s.tz}, nil
}

func TestManualTransactions_TodayIsTheShopsDay(t *testing.T) {
	d := deps{repo: newMemRepo(), outbox: &eventrecordtest.Outbox{}}
	// 23:30 UTC on 4 Dec is already 5 Dec in Amsterdam.
	late := time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)
	svc := bankingapp.NewService(mockDB(t), d.repo, d.outbox).WithClock(func() time.Time { return late }).
		WithShop(tzShop{tz: "Europe/Amsterdam"})
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
	require.NoError(t, err)

	_, err = svc.CreateTransaction(shopCtx(), a.ID, banking.TransactionInput{BookingDate: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC), AmountMinor: 100})
	assert.ErrorIs(t, err, banking.ErrDateInFuture)

	tx, err := svc.CreateTransaction(shopCtx(), a.ID, banking.TransactionInput{BookingDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), AmountMinor: 100})
	require.NoError(t, err, "the shop's today is accepted")
	_, err = svc.UpdateTransaction(shopCtx(), tx.ID, banking.TransactionInput{BookingDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), AmountMinor: 150})
	require.NoError(t, err)
}
