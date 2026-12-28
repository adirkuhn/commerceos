package mbimport

import (
	"context"
	"encoding/json"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// linkJournalDocument ties a Moneybird journal document to the journal
// entry it was booked as.
const linkJournalDocument = "journal_document"

// ErrJournalAccountMissing: a journal document books on a Moneybird ledger
// account that did not come in (such as a bank account's own), so it is
// not booked at all rather than on another account.
var ErrJournalAccountMissing = errs.New("MONEYBIRD_IMPORT_JOURNAL_ACCOUNT_MISSING",
	"the journal entry books on a ledger account that did not come in from Moneybird; book it by hand")

// NoteYearEndClosing: Moneybird's closing of a year is left out; the
// year is closed in the books here, which moves its result the same way.
const NoteYearEndClosing = "a year-end closing entry: not booked; close the year in the books' periods instead"

// journalDocument books one Moneybird journal document as Moneybird did:
// the same amounts on the accounts its ledger accounts became, each for
// the customer or supplier its contact became.
func (r *run) journalDocument(ctx context.Context, raw json.RawMessage) (string, error) {
	var d mbimport.JournalDocument
	if err := json.Unmarshal(raw, &d); err != nil {
		return "", errNotReadable
	}
	if d.YearEndClosing() {
		return "", r.note(ctx, mbimport.StepJournalDocuments, d.ID, NoteYearEndClosing)
	}
	e, err := d.Entry()
	if err != nil {
		return "", err
	}
	in := JournalEntry{Date: e.Date, Description: e.Description()}
	for _, l := range e.Lines {
		line, err := r.journalLine(ctx, l)
		if err != nil {
			return "", err
		}
		in.Lines = append(in.Lines, line)
	}
	return r.s.d.Targets.PostJournalEntry(ctx, in)
}

func (r *run) journalLine(ctx context.Context, l mbimport.JournalLine) (JournalLine, error) {
	account, ok, err := r.target(ctx, linkLedgerAccount, l.LedgerAccountID)
	if err != nil {
		return JournalLine{}, err
	}
	if !ok {
		return JournalLine{}, ErrJournalAccountMissing
	}
	out := JournalLine{AccountID: account, AmountMinor: l.AmountMinor, Description: l.Description}
	if l.ContactID == "" {
		return out, nil
	}
	// A contact may be both: the creditors take its supplier, any other
	// account its customer first.
	kinds := []string{linkCustomer, linkSupplier}
	if r.role(account) == ledger.RoleCreditors {
		kinds = []string{linkSupplier, linkCustomer}
	}
	for _, kind := range kinds {
		id, ok, err := r.target(ctx, kind, l.ContactID)
		if err != nil {
			return JournalLine{}, err
		}
		if !ok {
			continue
		}
		if kind == linkCustomer {
			out.CustomerID = &id
		} else {
			out.SupplierID = &id
		}
		break
	}
	return out, nil
}

// role is the role of the shop's account id; "" for none.
func (r *run) role(id string) ledger.Role {
	for _, a := range r.chart {
		if a.ID == id {
			return a.Role
		}
	}
	return ""
}
