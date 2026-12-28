package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
)

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func bankInput() banking.AccountInput {
	return banking.AccountInput{Name: " Main account ", Kind: banking.KindBank, IBAN: "nl91 abna 0417 1643 00", Currency: "eur", Active: true}
}

func TestNewAccount_NormalisesItsDetails(t *testing.T) {
	a, err := banking.NewAccount("t1", bankInput(), now)

	require.NoError(t, err)
	assert.Equal(t, "Main account", a.Name)
	assert.Equal(t, "NL91ABNA0417164300", a.IBAN)
	assert.Equal(t, "EUR", a.Currency)
	assert.Nil(t, a.LedgerAccountID)
}

func TestNewAccount_Refused(t *testing.T) {
	cases := map[string]struct {
		edit func(*banking.AccountInput)
		want error
	}{
		"no name":          {func(in *banking.AccountInput) { in.Name = " " }, banking.ErrNameRequired},
		"bad kind":         {func(in *banking.AccountInput) { in.Kind = "safe" }, banking.ErrInvalidKind},
		"provider on bank": {func(in *banking.AccountInput) { in.Provider = banking.ProviderStripe }, banking.ErrInvalidProvider},
		"provider missing": {func(in *banking.AccountInput) { in.Kind, in.IBAN = banking.KindPaymentProvider, "" }, banking.ErrInvalidProvider},
		"unknown provider": {func(in *banking.AccountInput) {
			in.Kind, in.IBAN, in.Provider = banking.KindPaymentProvider, "", "paypal"
		}, banking.ErrInvalidProvider},
		"bad IBAN":     {func(in *banking.AccountInput) { in.IBAN = "NL00ABNA0417164300" }, banking.ErrInvalidIBAN},
		"IBAN on cash": {func(in *banking.AccountInput) { in.Kind = banking.KindCash }, banking.ErrInvalidIBAN},
		"bad currency": {func(in *banking.AccountInput) { in.Currency = "euro" }, banking.ErrInvalidCurrency},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := bankInput()
			tc.edit(&in)
			_, err := banking.NewAccount("t1", in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestAccountRevise_CurrencyAndKindLockedOnceUsed(t *testing.T) {
	a, err := banking.NewAccount("t1", bankInput(), now)
	require.NoError(t, err)

	in := bankInput()
	in.Currency = "USD"
	assert.ErrorIs(t, a.Revise(in, true, now), banking.ErrCurrencyLocked)
	assert.Equal(t, "EUR", a.Currency)

	in = bankInput()
	in.Name, in.Active = "Renamed", false
	require.NoError(t, a.Revise(in, true, now))
	assert.Equal(t, "Renamed", a.Name)
	assert.False(t, a.Active)
}

func TestNewManual(t *testing.T) {
	a, _ := banking.NewAccount("t1", banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}, now)
	a.ID = "acc-1"

	tx, err := banking.NewManual(*a, banking.TransactionInput{BookingDate: now, AmountMinor: -450, Description: " coffee beans "}, now)

	require.NoError(t, err)
	assert.Equal(t, banking.SourceManual, tx.Source)
	assert.Equal(t, "acc-1", tx.AccountID)
	assert.Equal(t, "coffee beans", tx.Description)
	assert.Empty(t, tx.DedupeKey)
	assert.NoError(t, tx.CanDelete())
}

func TestNewManual_Refused(t *testing.T) {
	a, _ := banking.NewAccount("t1", banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}, now)
	cases := map[string]struct {
		in   banking.TransactionInput
		want error
	}{
		"zero":     {banking.TransactionInput{BookingDate: now}, banking.ErrAmountZero},
		"no date":  {banking.TransactionInput{AmountMinor: 1}, banking.ErrDateRequired},
		"future":   {banking.TransactionInput{BookingDate: now.AddDate(0, 0, 1), AmountMinor: 1}, banking.ErrDateInFuture},
		"bad iban": {banking.TransactionInput{BookingDate: now, AmountMinor: 1, CounterpartyIBAN: "NL00X"}, banking.ErrInvalidIBAN},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := banking.NewManual(*a, tc.in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}

	a.Active = false
	_, err := banking.NewManual(*a, banking.TransactionInput{BookingDate: now, AmountMinor: 1}, now)
	assert.ErrorIs(t, err, banking.ErrInactive)
}

func TestImportedTransactions_AreNotChangedByHand(t *testing.T) {
	tx := banking.Transaction{Source: banking.SourceFile}
	assert.ErrorIs(t, tx.Revise(banking.TransactionInput{BookingDate: now, AmountMinor: 1}, now), banking.ErrNotManual)
	assert.ErrorIs(t, tx.CanDelete(), banking.ErrNotManual)
}

func TestFromEntries_KeysFindTheSameRowsAgain(t *testing.T) {
	a := banking.Account{ID: "acc-1", TenantID: "t1"}
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	entries := []bankfile.Entry{
		{Date: day, Amount: 1000, Message: "Invoice  2026-0001", ContraAccount: "nl02 rabo 0123 4567 89", ContraName: "Example Client B.V."},
		{Date: day, Amount: -450, Message: "coffee"},
		{Date: day, Amount: -450, Message: "coffee"},
		{Date: day, Amount: 2000, TransactionID: "REF-1"},
	}

	first := banking.FromEntries(a, entries, now)
	again := banking.FromEntries(a, entries, now)

	require.Len(t, first, 4)
	assert.Equal(t, "Invoice 2026-0001", first[0].Description)
	assert.Equal(t, "NL02RABO0123456789", first[0].CounterpartyIBAN)
	assert.Equal(t, banking.SourceFile, first[0].Source)
	assert.NotEqual(t, first[1].DedupeKey, first[2].DedupeKey, "the same row twice is two transactions")
	for i := range first {
		assert.Equal(t, first[i].DedupeKey, again[i].DedupeKey)
	}

	moved := banking.FromEntries(a, []bankfile.Entry{{Date: day.AddDate(0, 0, 1), Amount: 2000, TransactionID: "REF-1"}}, now)
	assert.Equal(t, first[3].DedupeKey, moved[0].DedupeKey, "the bank's reference decides")
}

func TestNewSummary_TheBooksGiveTheBalance(t *testing.T) {
	ledger := "la-1"
	booked := int64(78000)
	a := banking.Account{ID: "acc", Kind: banking.KindPaymentProvider, LedgerAccountID: &ledger, OpeningBalanceMinor: 500}

	s := banking.NewSummary(a, banking.Figures{LedgerMinor: &booked, StatementMinor: 0, SinceStartMinor: -9700, Statements: 0, Booked: 12}, nil)
	assert.Equal(t, int64(78000), s.BalanceMinor, "the ledger balance, not the payouts")
	assert.Nil(t, s.StatementBalanceMinor, "no statement: nothing to compare")
	assert.Equal(t, 12, s.Transactions, "payments and payouts booked on it count")

	s = banking.NewSummary(a, banking.Figures{LedgerMinor: &booked, StatementMinor: 80000, Statements: 3, Booked: 2}, nil)
	assert.Equal(t, int64(78000), s.BalanceMinor)
	require.NotNil(t, s.StatementBalanceMinor)
	assert.Equal(t, int64(80500), *s.StatementBalanceMinor, "opening balance plus the statement")
	assert.Equal(t, 5, s.Transactions)
}

func TestNewSummary_WithoutLedgerAccountTheTransactionsGiveIt(t *testing.T) {
	a := banking.Account{ID: "acc", Kind: banking.KindBank, OpeningBalanceMinor: 1000}
	s := banking.NewSummary(a, banking.Figures{StatementMinor: 4000, SinceStartMinor: 2500, Statements: 4, Booked: 1}, nil)
	assert.Equal(t, int64(3500), s.BalanceMinor, "opening balance plus what moved since the start")
	assert.Nil(t, s.StatementBalanceMinor, "the balance is the statement's already")
	assert.Equal(t, 5, s.Transactions)
}

// #327: the statement says more than the books. The part from before the
// books start that no opening balance covers is a missing opening
// balance; only the rest is not booked yet.
func TestNewSummary_SplitsAMissingOpeningBalanceFromWhatIsNotBooked(t *testing.T) {
	ledger := "la-1"
	a := banking.Account{ID: "acc", Kind: banking.KindBank, LedgerAccountID: &ledger}

	// Everything since the books start booked (1000), no opening balance:
	// the 500 from before the start is all that is missing.
	booked := int64(1000)
	s := banking.NewSummary(a, banking.Figures{LedgerMinor: &booked, StatementMinor: 1500, BeforeStartMinor: 500, Statements: 4}, nil)
	assert.Equal(t, int64(500), s.MissingOpeningMinor)
	assert.Equal(t, int64(0), s.UnbookedMinor)

	// Both: 200 since the start not booked as well.
	booked = 800
	s = banking.NewSummary(a, banking.Figures{LedgerMinor: &booked, StatementMinor: 1500, BeforeStartMinor: 500, Statements: 4}, nil)
	assert.Equal(t, int64(500), s.MissingOpeningMinor)
	assert.Equal(t, int64(200), s.UnbookedMinor)

	// An opening balance booked for it: nothing missing.
	booked = 1500
	s = banking.NewSummary(a, banking.Figures{LedgerMinor: &booked, StatementMinor: 1500, BeforeStartMinor: 500, OpeningEntryMinor: 500, Statements: 4}, nil)
	assert.Equal(t, int64(0), s.MissingOpeningMinor)
	assert.Equal(t, int64(0), s.UnbookedMinor)

	// The account's own opening balance counts as from before the start.
	withOpening := a
	withOpening.OpeningBalanceMinor = 300
	booked = 1000
	s = banking.NewSummary(withOpening, banking.Figures{LedgerMinor: &booked, StatementMinor: 1000, Statements: 2}, nil)
	assert.Equal(t, int64(300), s.MissingOpeningMinor)
	assert.Equal(t, int64(0), s.UnbookedMinor)

	// No ledger account or no statement: nothing to split.
	s = banking.NewSummary(banking.Account{ID: "acc"}, banking.Figures{StatementMinor: 1500, BeforeStartMinor: 500, Statements: 4}, nil)
	assert.Zero(t, s.MissingOpeningMinor)
	assert.Zero(t, s.UnbookedMinor)
}
