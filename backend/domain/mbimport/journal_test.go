package mbimport_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func readJournal(t *testing.T, raw string) mbimport.JournalDocument {
	t.Helper()
	var d mbimport.JournalDocument
	require.NoError(t, json.Unmarshal([]byte(raw), &d))
	return d
}

func TestJournalDocument_Entry_debits_are_positive_credits_negative(t *testing.T) {
	d := readJournal(t, `{"id": "80", "reference": "Lease auto", "date": "2024-03-01",
	  "general_journal_document_entries": [
	    {"id": 1, "ledger_account_id": 5, "debit": "20003.60", "credit": "0.0", "description": " Auto ", "row_order": 1},
	    {"id": 2, "ledger_account_id": 6, "contact_id": 31, "debit": "0.0", "credit": "20003.60", "description": "Lease", "row_order": 2}
	  ]}`)

	e, err := d.Entry()

	require.NoError(t, err)
	assert.Equal(t, time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC), e.Date)
	assert.Equal(t, "Lease auto", e.Reference)
	assert.Equal(t, []mbimport.JournalLine{
		{LedgerAccountID: "5", AmountMinor: 2000360, Description: "Auto"},
		{LedgerAccountID: "6", ContactID: "31", AmountMinor: -2000360, Description: "Lease"},
	}, e.Lines)
}

func TestJournalDocument_Entry_keeps_Moneybirds_row_order_and_drops_empty_rows(t *testing.T) {
	d := readJournal(t, `{"id": "81", "date": "2025-12-31", "general_journal_document_entries": [
	    {"ledger_account_id": 6, "debit": "0", "credit": "10", "row_order": 3},
	    {"ledger_account_id": 7, "debit": "0", "credit": "0", "row_order": 2},
	    {"ledger_account_id": 5, "debit": "10", "credit": "0", "row_order": 1}
	  ]}`)

	e, err := d.Entry()

	require.NoError(t, err)
	require.Len(t, e.Lines, 2)
	assert.Equal(t, mbimport.ID("5"), e.Lines[0].LedgerAccountID)
	assert.Equal(t, mbimport.ID("6"), e.Lines[1].LedgerAccountID)
}

func TestJournalDocument_Entry_a_row_with_debit_and_credit_books_the_difference(t *testing.T) {
	d := readJournal(t, `{"id": "82", "date": "2025-01-01", "general_journal_document_entries": [
	    {"ledger_account_id": 5, "debit": "15", "credit": "5", "row_order": 1},
	    {"ledger_account_id": 6, "debit": "0", "credit": "10", "row_order": 2}
	  ]}`)

	e, err := d.Entry()

	require.NoError(t, err)
	assert.Equal(t, int64(1000), e.Lines[0].AmountMinor)
}

func TestJournalDocument_Entry_refuses_what_cannot_be_booked(t *testing.T) {
	cases := map[string]struct {
		raw  string
		want error
	}{
		"no date": {`{"id": "1", "date": "", "general_journal_document_entries": [
		    {"ledger_account_id": 5, "debit": "1", "credit": "0"}, {"ledger_account_id": 6, "debit": "0", "credit": "1"}]}`, mbimport.ErrNotADate},
		"unbalanced": {`{"id": "1", "date": "2025-01-01", "general_journal_document_entries": [
		    {"ledger_account_id": 5, "debit": "1", "credit": "0"}, {"ledger_account_id": 6, "debit": "0", "credit": "2"}]}`, mbimport.ErrJournalUnbalanced},
		"one line": {`{"id": "1", "date": "2025-01-01", "general_journal_document_entries": [
		    {"ledger_account_id": 5, "debit": "0", "credit": "0"}, {"ledger_account_id": 6, "debit": "0", "credit": "0"}]}`, mbimport.ErrJournalEmpty},
		"no account": {`{"id": "1", "date": "2025-01-01", "general_journal_document_entries": [
		    {"debit": "1", "credit": "0"}, {"ledger_account_id": 6, "debit": "0", "credit": "1"}]}`, mbimport.ErrJournalNoAccount},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := readJournal(t, c.raw).Entry()
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestJournalDocument_Description_names_the_reference(t *testing.T) {
	assert.Equal(t, "Moneybird journal: Lease auto", mbimport.JournalEntry{Reference: " Lease auto "}.Description())
	assert.Equal(t, "Moneybird journal", mbimport.JournalEntry{}.Description())
}

func TestJournalDocument_YearEndClosing(t *testing.T) {
	assert.True(t, readJournal(t, `{"id": "1", "journal_type": "fiscal_year_ending"}`).YearEndClosing())
	assert.False(t, readJournal(t, `{"id": "1", "journal_type": null}`).YearEndClosing())
}
