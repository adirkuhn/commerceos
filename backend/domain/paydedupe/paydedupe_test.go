package paydedupe

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func ptr(s string) *string { return &s }

func TestMatchExisting_linksTheSamePaymentWithinTwoDays(t *testing.T) {
	stored := []Payment{{ID: "p1", PaidOn: day(10), AmountMinor: 5000}}
	got := MatchExisting(stored, []Candidate{{PaidOn: day(12), AmountMinor: 5000}})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "p1"}}, got)
}

func TestMatchExisting_notWhenFurtherApartOrAnotherAmount(t *testing.T) {
	stored := []Payment{{ID: "p1", PaidOn: day(10), AmountMinor: 5000}}
	assert.Empty(t, MatchExisting(stored, []Candidate{{PaidOn: day(13), AmountMinor: 5000}}))
	assert.Empty(t, MatchExisting(stored, []Candidate{{PaidOn: day(10), AmountMinor: 5001}}))
}

func TestMatchExisting_oneToOne(t *testing.T) {
	// Two genuine part payments of 50.00 come in; one is stored already.
	stored := []Payment{{ID: "p1", PaidOn: day(10), AmountMinor: 5000}}
	got := MatchExisting(stored, []Candidate{{PaidOn: day(10), AmountMinor: 5000}, {PaidOn: day(10), AmountMinor: 5000}})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "p1"}}, got)
}

func TestMatchExisting_neverTwoBankTransactions(t *testing.T) {
	stored := []Payment{{ID: "p1", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t1")}}
	assert.Empty(t, MatchExisting(stored, []Candidate{{PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t2")}}))
	assert.Len(t, MatchExisting(stored, []Candidate{{PaidOn: day(10), AmountMinor: 5000}}), 1)
}

func TestMatchExisting_takesTheNearestDate(t *testing.T) {
	stored := []Payment{{ID: "far", PaidOn: day(8), AmountMinor: 5000}, {ID: "near", PaidOn: day(10), AmountMinor: 5000}}
	got := MatchExisting(stored, []Candidate{{PaidOn: day(10), AmountMinor: 5000}})
	assert.Equal(t, "near", got[0].ID)
}

func TestSuspected_bankAndRecorded(t *testing.T) {
	ps := []Payment{
		{ID: "imp", PaidOn: day(10), AmountMinor: 10000, Refs: []dedupe.Ref{{Source: SourceBookkeepingImport, ExternalID: "x"}}},
		{ID: "bank", PaidOn: day(11), AmountMinor: 10000, BankTransactionID: ptr("t1")},
	}
	got := Suspected(10000, 20000, ps)
	require.Len(t, got, 1)
	assert.Equal(t, "bank", got[0].Keep.ID)
	assert.Equal(t, "imp", got[0].Drop.ID)
	assert.Equal(t, ReasonBankAndRecorded, got[0].Reason)
}

func TestSuspected_onlyWhenOverpaid(t *testing.T) {
	ps := []Payment{
		{ID: "a", PaidOn: day(10), AmountMinor: 5000, Refs: []dedupe.Ref{{Source: SourceOrder, ExternalID: "o"}}},
		{ID: "b", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t1")},
	}
	assert.Empty(t, Suspected(10000, 10000, ps), "two part payments that pay the invoice")
}

func TestSuspected_neverTwoBankOrTwoManual(t *testing.T) {
	two := []Payment{
		{ID: "a", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t1")},
		{ID: "b", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t2")},
	}
	assert.Empty(t, Suspected(5000, 10000, two))
	manual := []Payment{{ID: "a", PaidOn: day(10), AmountMinor: 5000}, {ID: "b", PaidOn: day(10), AmountMinor: 5000}}
	assert.Empty(t, Suspected(5000, 10000, manual))
}

func TestSuspected_twoSourcesKeepsTheBookedOne(t *testing.T) {
	ps := []Payment{
		{ID: "typed", PaidOn: day(10), AmountMinor: 5000, CreatedAt: day(1)},
		{ID: "rule", PaidOn: day(9), AmountMinor: 5000, LedgerAccountID: ptr("acc"), Refs: []dedupe.Ref{{Source: SourceOrder, ExternalID: "o"}}, CreatedAt: day(2)},
	}
	got := Suspected(5000, 10000, ps)
	require.Len(t, got, 1)
	assert.Equal(t, "rule", got[0].Keep.ID)
	assert.Equal(t, ReasonTwoSources, got[0].Reason)
}

func TestSuspected_neverRemovesMoreThanOverpaid(t *testing.T) {
	ps := []Payment{
		{ID: "a", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t1")},
		{ID: "b", PaidOn: day(10), AmountMinor: 5000},
		{ID: "c", PaidOn: day(11), AmountMinor: 5000, BankTransactionID: ptr("t2")},
		{ID: "d", PaidOn: day(11), AmountMinor: 5000},
	}
	// Owed 150, paid 200: one of them is recorded twice, not two.
	assert.Len(t, Suspected(15000, 20000, ps), 1)
}

func TestSuspected_supplierRefund(t *testing.T) {
	ps := []Payment{
		{ID: "a", PaidOn: day(10), AmountMinor: -3000, BankTransactionID: ptr("t1")},
		{ID: "b", PaidOn: day(10), AmountMinor: -3000, Refs: []dedupe.Ref{{Source: SourceBookkeepingImport, ExternalID: "x"}}},
	}
	assert.Len(t, Suspected(-3000, -6000, ps), 1)
}

func TestCheckMerge(t *testing.T) {
	bank := Payment{ID: "bank", DocumentID: "d", PaidOn: day(10), AmountMinor: 5000, BankTransactionID: ptr("t1")}
	rec := Payment{ID: "rec", DocumentID: "d", PaidOn: day(11), AmountMinor: 5000}
	assert.NoError(t, CheckMerge(bank, rec, 5000, 10000))
	assert.ErrorIs(t, CheckMerge(rec, bank, 5000, 10000), ErrMergeKeepBank)
	assert.ErrorIs(t, CheckMerge(bank, bank, 5000, 10000), ErrMergeSame)
	other := rec
	other.DocumentID = "e"
	assert.ErrorIs(t, CheckMerge(bank, other, 5000, 10000), ErrMergeDocuments)
	other = rec
	other.AmountMinor = 4000
	assert.ErrorIs(t, CheckMerge(bank, other, 5000, 9000), ErrMergeAmounts)
	other = rec
	other.PaidOn = day(13)
	assert.ErrorIs(t, CheckMerge(bank, other, 5000, 10000), ErrMergeDates)
	other = rec
	other.BankTransactionID = ptr("t2")
	assert.ErrorIs(t, CheckMerge(bank, other, 5000, 10000), ErrMergeBothBank)
	assert.ErrorIs(t, CheckMerge(bank, rec, 10000, 10000), ErrMergeNotOverpaid)
}

func TestSource(t *testing.T) {
	assert.Equal(t, SourceBank, Payment{BankTransactionID: ptr("t")}.Source())
	assert.Equal(t, SourceOrder, Payment{Refs: []dedupe.Ref{{Source: SourceOrder, ExternalID: "o"}}}.Source())
	assert.Equal(t, SourceManual, Payment{}.Source())
}

func TestExisting_neverFoldsTheSourcesOwn(t *testing.T) {
	imp := dedupe.Ref{Source: SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "1"}
	stored := []Payment{{ID: "p1", PaidOn: day(10), AmountMinor: 5000, Refs: []dedupe.Ref{imp}}}
	_, found := Existing(stored, dedupe.Ref{Source: SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "2"}, Candidate{PaidOn: day(10), AmountMinor: 5000})
	assert.False(t, found, "a second part payment of the same import")
	id, found := Existing(stored, dedupe.Ref{Source: SourceOrder, ExternalID: "o"}, Candidate{PaidOn: day(11), AmountMinor: 5000})
	assert.True(t, found)
	assert.Equal(t, "p1", id)
}

func TestCheckMerge_keepsTheOneBookedOnAnAccount(t *testing.T) {
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	acct := "acct-1"
	booked := Payment{ID: "a", DocumentID: "d", PaidOn: day, AmountMinor: 500, LedgerAccountID: &acct}
	waiting := Payment{ID: "b", DocumentID: "d", PaidOn: day, AmountMinor: 500}
	assert.ErrorIs(t, CheckMerge(waiting, booked, 500, 1000), ErrMergeKeepBank)
	assert.NoError(t, CheckMerge(booked, waiting, 500, 1000))
}
