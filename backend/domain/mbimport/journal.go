package mbimport

import (
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrJournalEmpty      = errs.New("MONEYBIRD_IMPORT_JOURNAL_EMPTY", "the journal entry has fewer than two lines with an amount")
	ErrJournalUnbalanced = errs.New("MONEYBIRD_IMPORT_JOURNAL_UNBALANCED", "the journal entry's debits and credits differ")
	ErrJournalNoAccount  = errs.New("MONEYBIRD_IMPORT_JOURNAL_NO_ACCOUNT", "a line of the journal entry has no ledger account")
)

// JournalDocument is a general journal document: an entry booked by hand
// in Moneybird, such as a loan, a correction or an opening balance.
type JournalDocument struct {
	ID        ID      `json:"id"`
	Reference *string `json:"reference"`
	Date      string  `json:"date"`
	// JournalType is "fiscal_year_ending" for Moneybird's closing of a
	// year, empty for any other entry.
	JournalType *string         `json:"journal_type"`
	Rows        []JournalRowRaw `json:"general_journal_document_entries"`
}

// journalYearEnd is Moneybird's journal type of a year's closing entry.
const journalYearEnd = "fiscal_year_ending"

// YearEndClosing says the document is Moneybird's closing of a year: the
// year's result moved into equity. The shop's books close a year
// themselves (periods), so it is not booked again.
func (d JournalDocument) YearEndClosing() bool { return Text(d.JournalType) == journalYearEnd }

// JournalRowRaw is one row of a journal document as Moneybird writes it.
type JournalRowRaw struct {
	LedgerAccountID *ID     `json:"ledger_account_id"`
	ContactID       *ID     `json:"contact_id"`
	Debit           Decimal `json:"debit"`
	Credit          Decimal `json:"credit"`
	Description     *string `json:"description"`
	RowOrder        int     `json:"row_order"`
}

// JournalEntry is a journal document read: its day, reference and lines
// in Moneybird's order.
type JournalEntry struct {
	Date      time.Time
	Reference string
	Lines     []JournalLine
}

// JournalLine is one amount on a Moneybird ledger account: positive a
// debit, negative a credit; ContactID the contact it is booked for, if
// any.
type JournalLine struct {
	LedgerAccountID ID
	ContactID       ID
	AmountMinor     int64
	Description     string
}

// Description is the entry's text in the shop's journal.
func (e JournalEntry) Description() string {
	if r := strings.TrimSpace(e.Reference); r != "" {
		return "Moneybird journal: " + r
	}
	return "Moneybird journal"
}

// Entry reads the document as it is booked: each row its debit less its
// credit, rows without an amount left out. It refuses an entry that does
// not balance, has fewer than two lines or a line without an account.
func (d JournalDocument) Entry() (JournalEntry, error) {
	date, err := Date(d.Date)
	if err != nil {
		return JournalEntry{}, err
	}
	rows := slices.Clone(d.Rows)
	slices.SortStableFunc(rows, func(a, b JournalRowRaw) int { return a.RowOrder - b.RowOrder })
	out := JournalEntry{Date: date, Reference: Text(d.Reference)}
	var sum int64
	for _, r := range rows {
		debit, err := Minor(r.Debit)
		if err != nil {
			return JournalEntry{}, err
		}
		credit, err := Minor(r.Credit)
		if err != nil {
			return JournalEntry{}, err
		}
		amount := debit - credit
		if amount == 0 {
			continue
		}
		if Ref(r.LedgerAccountID) == "" {
			return JournalEntry{}, ErrJournalNoAccount
		}
		sum += amount
		out.Lines = append(out.Lines, JournalLine{LedgerAccountID: Ref(r.LedgerAccountID), ContactID: Ref(r.ContactID),
			AmountMinor: amount, Description: Text(r.Description)})
	}
	if len(out.Lines) < 2 {
		return JournalEntry{}, ErrJournalEmpty
	}
	if sum != 0 {
		return JournalEntry{}, ErrJournalUnbalanced
	}
	return out, nil
}
