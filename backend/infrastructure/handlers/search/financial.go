package search

import (
	openapi_types "github.com/oapi-codegen/runtime/types"

	gensearch "github.com/adirkuhn/commerceos/api/search"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
)

func journalResults(in []journal.Entry) []gensearch.SearchJournalEntryResult {
	out := make([]gensearch.SearchJournalEntryResult, len(in))
	for i, e := range in {
		out[i] = gensearch.SearchJournalEntryResult{Id: e.ID, Date: openapi_types.Date{Time: e.Date}, Description: e.Description, Kind: string(e.Kind)}
	}
	return out
}

func incomingResults(in []incoming.Document) []gensearch.SearchIncomingDocumentResult {
	out := make([]gensearch.SearchIncomingDocumentResult, len(in))
	for i, d := range in {
		out[i] = gensearch.SearchIncomingDocumentResult{Id: d.ID, Kind: string(d.Kind), Status: string(d.Status), Reference: d.Reference,
			SupplierName: d.SupplierName}
		if d.DocumentDate != nil {
			out[i].DocumentDate = &openapi_types.Date{Time: *d.DocumentDate}
		}
	}
	return out
}

func bankResults(in []banking.Transaction) []gensearch.SearchBankTransactionResult {
	out := make([]gensearch.SearchBankTransactionResult, len(in))
	for i, t := range in {
		out[i] = gensearch.SearchBankTransactionResult{Id: t.ID, AccountId: t.AccountID, BookingDate: openapi_types.Date{Time: t.BookingDate},
			AmountMinor: t.AmountMinor, CounterpartyName: t.CounterpartyName, Description: t.Description}
	}
	return out
}
