package bookkeeping_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// accountStore keeps a chart in memory and what refers to its accounts.
type accountStore struct {
	accounts []ledger.Account
	usage    map[string]ledger.Usage
	deleted  []string
	usageFor [][]string
	// What a merge finds and did (MergePlan, Merge).
	mergeUses []ledger.MergeUse
	intoBank  bool
	merged    [][2]string
}

func (s *accountStore) List(context.Context) ([]ledger.Account, error) { return s.accounts, nil }
func (s *accountStore) Get(_ context.Context, id string) (ledger.Account, error) {
	for _, a := range s.accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return ledger.Account{}, ledger.ErrAccountNotFound
}
func (s *accountStore) CreateAll(_ context.Context, list []ledger.Account) error {
	for i := range list {
		list[i].ID = fmt.Sprintf("new%d", len(s.accounts))
		s.accounts = append(s.accounts, list[i])
	}
	return nil
}
func (s *accountStore) Update(_ context.Context, a ledger.Account) error {
	for i := range s.accounts {
		if s.accounts[i].ID == a.ID {
			s.accounts[i] = a
		}
	}
	return nil
}
func (s *accountStore) SetArchived(_ context.Context, id string, at *time.Time) error {
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			s.accounts[i].ArchivedAt = at
		}
	}
	return nil
}
func (s *accountStore) Delete(_ context.Context, id string) error {
	s.deleted = append(s.deleted, id)
	return nil
}
func (s *accountStore) Usage(_ context.Context, ids []string) (map[string]ledger.Usage, error) {
	s.usageFor = append(s.usageFor, ids)
	out := map[string]ledger.Usage{}
	for _, id := range ids {
		if u, ok := s.usage[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

func newAccountStore() *accountStore {
	return &accountStore{accounts: []ledger.Account{
		{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors, Position: 0},
		{ID: "rent", Code: "4000", Name: "Rent", Type: ledger.Expenses, Position: 1},
		{ID: "office", Code: "4100", Name: "Office", Type: ledger.Expenses, Position: 2},
	}, usage: map[string]ledger.Usage{
		"deb":  {Booked: true, Used: true},
		"rent": {Booked: true, Used: true},
	}}
}

func accountsUC(t *testing.T, s *accountStore, out *eventrecordtest.Outbox) *appbookkeeping.LedgerAccountsUseCase {
	return appbookkeeping.NewLedgerAccountsUseCase(newMockGormDB(t), s, out)
}

func ptrOf[T any](v T) *T { return &v }

func TestCreateLedgerAccount_addsAtTheEndAndRecordsIt(t *testing.T) {
	s, out := newAccountStore(), &eventrecordtest.Outbox{}
	got, err := accountsUC(t, s, out).Create(shopCtx(), ledger.Draft{Code: "4200", Name: "Software", Type: ledger.Expenses})
	require.NoError(t, err)
	assert.NotEmpty(t, got.ID)
	assert.Equal(t, 3, got.Position)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.ledger_account.created", ev.Subject)
	assert.Equal(t, "4200", ev.Payload["data"].(map[string]any)["code"])
}

func TestCreateLedgerAccount_refusals(t *testing.T) {
	_, err := accountsUC(t, newAccountStore(), &eventrecordtest.Outbox{}).Create(shopCtx(), ledger.Draft{Code: "4000", Name: "Again", Type: ledger.Expenses})
	assert.ErrorIs(t, err, ledger.ErrAccountCodeTaken)
	_, err = accountsUC(t, newAccountStore(), &eventrecordtest.Outbox{}).Create(shopCtx(), ledger.Draft{Code: "4300", Name: "", Type: ledger.Expenses})
	assert.ErrorIs(t, err, ledger.ErrAccountNameRequired)
	_, err = accountsUC(t, &accountStore{}, &eventrecordtest.Outbox{}).Create(shopCtx(), ledger.Draft{Code: "1", Name: "x", Type: ledger.Expenses})
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)
}

func TestUpdateLedgerAccount_renamesABookedAccount(t *testing.T) {
	s, out := newAccountStore(), &eventrecordtest.Outbox{}
	got, err := accountsUC(t, s, out).Update(shopCtx(), "rent", ledger.Change{Code: ptrOf("4010"), Name: ptrOf("Rent and lease")})
	require.NoError(t, err)
	assert.Equal(t, "4010", got.Code)
	assert.Equal(t, "Rent and lease", s.accounts[1].Name)
	assert.Empty(t, s.usageFor, "no type change, no usage read")
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.ledger_account.updated", ev.Subject)
	assert.Equal(t, []any{"code", "name"}, ev.Payload["data"].(map[string]any)["fields"])
}

func TestUpdateLedgerAccount_typeOnlyWhileUnbooked(t *testing.T) {
	s := newAccountStore()
	_, err := accountsUC(t, s, &eventrecordtest.Outbox{}).Update(shopCtx(), "rent", ledger.Change{Type: ptrOf(ledger.CostOfSales)})
	assert.ErrorIs(t, err, ledger.ErrAccountTypeBooked)
	got, err := accountsUC(t, s, &eventrecordtest.Outbox{}).Update(shopCtx(), "office", ledger.Change{Type: ptrOf(ledger.CostOfSales)})
	require.NoError(t, err)
	assert.Equal(t, ledger.CostOfSales, got.Type)
}

func TestUpdateLedgerAccount_refusals(t *testing.T) {
	_, err := accountsUC(t, newAccountStore(), &eventrecordtest.Outbox{}).Update(shopCtx(), "office", ledger.Change{Code: ptrOf("4000")})
	assert.ErrorIs(t, err, ledger.ErrAccountCodeTaken)
	_, err = accountsUC(t, newAccountStore(), &eventrecordtest.Outbox{}).Update(shopCtx(), "nope", ledger.Change{Name: ptrOf("x")})
	assert.ErrorIs(t, err, ledger.ErrAccountNotFound)
}

func TestUpdateLedgerAccount_noChangeRecordsNothing(t *testing.T) {
	out := &eventrecordtest.Outbox{}
	_, err := accountsUC(t, newAccountStore(), out).Update(shopCtx(), "rent", ledger.Change{Name: ptrOf(" Rent "), Type: ptrOf(ledger.Expenses)})
	require.NoError(t, err)
	assert.Empty(t, out.Events)
}

func TestArchiveAndRestoreLedgerAccount(t *testing.T) {
	s, out := newAccountStore(), &eventrecordtest.Outbox{}
	uc := func() *appbookkeeping.LedgerAccountsUseCase { return accountsUC(t, s, out) }
	got, err := uc().Archive(shopCtx(), "rent")
	require.NoError(t, err)
	assert.True(t, got.Archived())
	assert.True(t, s.accounts[1].Archived())
	_, err = uc().Archive(shopCtx(), "rent")
	require.NoError(t, err, "archiving twice is no change")
	got, err = uc().Restore(shopCtx(), "rent")
	require.NoError(t, err)
	assert.False(t, got.Archived())
	require.Len(t, out.Events, 2)
	assert.Equal(t, "bookkeeping.ledger_account.archived", out.Events[0].Subject)
	assert.Equal(t, "bookkeeping.ledger_account.restored", out.Events[1].Subject)

	_, err = uc().Archive(shopCtx(), "deb")
	assert.ErrorIs(t, err, ledger.ErrAccountHasRole)
}

func TestDeleteLedgerAccount_onlyWhenNothingRefersToIt(t *testing.T) {
	s, out := newAccountStore(), &eventrecordtest.Outbox{}
	uc := func() *appbookkeeping.LedgerAccountsUseCase { return accountsUC(t, s, out) }
	assert.ErrorIs(t, uc().Delete(shopCtx(), "rent"), ledger.ErrAccountInUse)
	assert.ErrorIs(t, uc().Delete(shopCtx(), "deb"), ledger.ErrAccountHasRole)
	s.usage["office"] = ledger.Usage{Used: true}
	assert.ErrorIs(t, uc().Delete(shopCtx(), "office"), ledger.ErrAccountInUse, "used by a document line, a rule or a memory")
	delete(s.usage, "office")
	require.NoError(t, uc().Delete(shopCtx(), "office"))
	assert.Equal(t, []string{"office"}, s.deleted)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.ledger_account.deleted", ev.Subject)
}

func TestLedgerAccountUsage_coversTheWholeChart(t *testing.T) {
	s := newAccountStore()
	got, err := accountsUC(t, s, &eventrecordtest.Outbox{}).Usage(shopCtx())
	require.NoError(t, err)
	assert.Equal(t, []string{"deb", "rent", "office"}, s.usageFor[0])
	assert.True(t, got["rent"].Booked)
	_, ok := got["office"]
	assert.False(t, ok)
}
