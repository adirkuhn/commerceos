package search

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

// ModuleChecker answers whether a module is on for the shop in ctx
// (application/settings.ModuleGate).
type ModuleChecker interface {
	Enabled(ctx context.Context, id settingsDomain.Module) (bool, error)
}

// JournalSearcher lists journal entries by their text (repositories.JournalRepo).
type JournalSearcher interface {
	List(ctx context.Context, f journal.Filter) ([]journal.Entry, int, error)
}

// IncomingSearcher lists purchase invoices, receipts and other incoming
// documents (repositories.IncomingDocumentRepo).
type IncomingSearcher interface {
	List(ctx context.Context, f incoming.Filter) ([]incoming.Document, error)
}

// BankSearcher lists bank transactions (repositories.BankingRepo).
type BankSearcher interface {
	ListTransactions(ctx context.Context, f banking.Filter) ([]banking.Transaction, int, error)
}

type financialSearch struct {
	modules  ModuleChecker
	journal  JournalSearcher
	incoming IncomingSearcher
	bank     BankSearcher
}

// WithFinancial adds journal entries, incoming documents and bank
// transactions to the search, while the shop has the Financial module on.
func (uc *GlobalSearchUseCase) WithFinancial(modules ModuleChecker, j JournalSearcher, in IncomingSearcher, b BankSearcher) *GlobalSearchUseCase {
	uc.fin = &financialSearch{modules: modules, journal: j, incoming: in, bank: b}
	return uc
}

// on says whether the financial kinds are searched for the shop in ctx;
// asked before the search's own transaction, as the gate opens its own.
func (f *financialSearch) on(ctx context.Context) (bool, error) {
	if f == nil {
		return false, nil
	}
	on, err := f.modules.Enabled(ctx, settingsDomain.ModuleFinancial)
	if err != nil {
		return false, fmt.Errorf("search financial module: %w", err)
	}
	return on, nil
}

// search fills the financial kinds of result, limit of each.
func (f *financialSearch) search(ctx context.Context, query string, limit int, result *GlobalSearchResult) error {
	entries, _, err := f.journal.List(ctx, journal.Filter{Text: query, Page: 1, PerPage: limit})
	if err != nil {
		return fmt.Errorf("search journal entries: %w", err)
	}
	result.JournalEntries = entries
	docs, err := f.incoming.List(ctx, incoming.Filter{Query: query, Limit: limit})
	if err != nil {
		return fmt.Errorf("search incoming documents: %w", err)
	}
	result.IncomingDocuments = docs
	txs, _, err := f.bank.ListTransactions(ctx, banking.Filter{Text: query, Page: 1, PerPage: limit})
	if err != nil {
		return fmt.Errorf("search bank transactions: %w", err)
	}
	result.BankTransactions = txs
	return nil
}
