package mbimport_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/periods"
)

const journalPath = "documents/general_journal_documents"

// withJournal gives the administration's journal documents.
func withJournal(f *fixture, docs ...string) {
	f.reader.records[journalPath] = docs
}

// journalProblems are the problems of the journal documents step, as
// "id: message".
func journalProblems(t *testing.T, f *fixture) []string {
	t.Helper()
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	var out []string
	for _, p := range st.Problems {
		if p.Step == mbimport.StepJournalDocuments && !p.Note {
			out = append(out, string(p.SourceID)+": "+p.Message)
		}
	}
	return out
}

func TestRunDue_books_Moneybirds_journal_documents_on_the_accounts_they_became(t *testing.T) {
	f := setUp(t)
	withJournal(f, `{"id": 80, "reference": "Lease", "date": "2024-03-01", "general_journal_document_entries": [
	    {"ledger_account_id": 3, "debit": "200.00", "credit": "0", "description": "Car", "row_order": 1},
	    {"ledger_account_id": 2, "contact_id": 31, "debit": "0", "credit": "150.00", "row_order": 2},
	    {"ledger_account_id": 1, "contact_id": 30, "debit": "0", "credit": "50.00", "row_order": 3}
	  ]}`)

	importAll(t, f)

	require.Len(t, f.shop.entries, 1)
	assert.Equal(t, appmb.JournalEntry{
		Date:        time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC),
		Description: "Moneybird journal: Lease",
		Lines: []appmb.JournalLine{
			{AccountID: "acc-0100", AmountMinor: 20000, Description: "Car"},
			{AccountID: "acc-4700", AmountMinor: -15000, SupplierID: str("sup-1")},
			{AccountID: "rev", AmountMinor: -5000, CustomerID: str("cust-1")},
		},
	}, f.shop.entries[0])
	assert.Empty(t, journalProblems(t, f))
}

func TestRunDue_journal_documents_come_in_once(t *testing.T) {
	f := setUp(t)
	withJournal(f, `{"id": 80, "date": "2024-03-01", "general_journal_document_entries": [
	    {"ledger_account_id": 3, "debit": "1", "credit": "0"}, {"ledger_account_id": 2, "debit": "0", "credit": "1"}]}`)
	importAll(t, f)

	importAll(t, f)

	assert.Len(t, f.shop.entries, 1)
}

func TestRunDue_a_journal_document_on_an_account_not_taken_in_is_a_problem(t *testing.T) {
	f := setUp(t)
	// Ledger account 4 is Moneybird's bank account: it did not come in.
	withJournal(f, `{"id": 81, "date": "2024-03-01", "general_journal_document_entries": [
	    {"ledger_account_id": 4, "debit": "1", "credit": "0"}, {"ledger_account_id": 2, "debit": "0", "credit": "1"}]}`,
		`{"id": 82, "date": "2024-03-01", "general_journal_document_entries": [
	    {"ledger_account_id": 3, "debit": "1", "credit": "0"}, {"ledger_account_id": 2, "debit": "0", "credit": "2"}]}`)

	importAll(t, f)

	assert.Empty(t, f.shop.entries, "nothing is booked on another account than Moneybird's")
	assert.ElementsMatch(t, []string{
		"81: " + appmb.ErrJournalAccountMissing.Error(),
		"82: " + mbimport.ErrJournalUnbalanced.Error(),
	}, journalProblems(t, f))
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	for _, s := range st.Job.Progress {
		if s.Kind == mbimport.StepJournalDocuments {
			assert.Equal(t, mbimport.StepProgress{Kind: s.Kind, Total: 2, Done: 0, Failed: 2}, s)
		}
	}
}

func TestRunDue_a_journal_document_the_books_refuse_is_a_problem(t *testing.T) {
	f := setUp(t)
	f.shop.refuse = map[string]error{"Moneybird journal: Old": periods.ErrLocked}
	withJournal(f, `{"id": 83, "reference": "Old", "date": "2022-01-01", "general_journal_document_entries": [
	    {"ledger_account_id": 3, "debit": "1", "credit": "0"}, {"ledger_account_id": 2, "debit": "0", "credit": "1"}]}`)

	importAll(t, f)

	assert.Equal(t, []string{"83: " + periods.ErrLocked.Error()}, journalProblems(t, f))
}

func TestRunDue_a_year_end_closing_is_not_booked_but_noted(t *testing.T) {
	f := setUp(t)
	withJournal(f, `{"id": 84, "journal_type": "fiscal_year_ending", "date": "2024-12-31", "general_journal_document_entries": [
	    {"ledger_account_id": 1, "debit": "50", "credit": "0"}, {"ledger_account_id": 3, "debit": "0", "credit": "50"}]}`)

	importAll(t, f)

	assert.Empty(t, f.shop.entries, "the year is closed here, in the books' periods")
	assert.Empty(t, journalProblems(t, f))
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	var notes []string
	for _, p := range st.Problems {
		if p.Step == mbimport.StepJournalDocuments && p.Note {
			notes = append(notes, string(p.SourceID)+": "+p.Message)
		}
	}
	assert.Equal(t, []string{"84: " + appmb.NoteYearEndClosing}, notes)
}
