package search_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appsearch "github.com/adirkuhn/commerceos/application/search"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

type modules struct {
	on    bool
	err   error
	asked []settingsDomain.Module
}

func (m *modules) Enabled(_ context.Context, id settingsDomain.Module) (bool, error) {
	m.asked = append(m.asked, id)
	return m.on, m.err
}

type finRepos struct {
	journalFilter  journal.Filter
	incomingFilter incoming.Filter
	bankFilter     banking.Filter
	calls          int
}

func (f *finRepos) List(_ context.Context, fl journal.Filter) ([]journal.Entry, int, error) {
	f.calls++
	f.journalFilter = fl
	return []journal.Entry{{ID: "je-1", Description: "Rent March"}}, 1, nil
}

type incomingRepo struct{ f *finRepos }

func (r incomingRepo) List(_ context.Context, fl incoming.Filter) ([]incoming.Document, error) {
	r.f.calls++
	r.f.incomingFilter = fl
	return []incoming.Document{{ID: "in-1", Reference: "INV-77"}}, nil
}

func (f *finRepos) ListTransactions(_ context.Context, fl banking.Filter) ([]banking.Transaction, int, error) {
	f.calls++
	f.bankFilter = fl
	return []banking.Transaction{{ID: "tx-1", Description: "Rent"}}, 1, nil
}

func emptyRepos() (*stubProductRepo, *stubSupplierRepo, *stubCustomerRepo, *stubSalesOrderRepo) {
	return &stubProductRepo{listFn: func(context.Context, pmsDomain.ProductFilter) ([]pmsDomain.Product, int64, error) { return nil, 0, nil }},
		&stubSupplierRepo{searchFn: func(context.Context, string, int) ([]suppliersDomain.Supplier, error) { return nil, nil }},
		&stubCustomerRepo{searchFn: func(context.Context, string, int) ([]customersDomain.Customer, error) { return nil, nil }},
		&stubSalesOrderRepo{searchFn: func(context.Context, string, int) ([]omsDomain.SalesOrder, error) { return nil, nil }}
}

func TestGlobalSearch_financialKindsWhileTheModuleIsOn(t *testing.T) {
	p, s, c, o := emptyRepos()
	fin := &finRepos{}
	gate := &modules{on: true}
	uc := appsearch.NewGlobalSearchUseCase(newMockGormDB(t), p, s, c, o).WithFinancial(gate, fin, incomingRepo{fin}, fin)

	result, err := uc.Execute(context.Background(), "rent", 7)

	require.NoError(t, err)
	assert.Equal(t, []settingsDomain.Module{settingsDomain.ModuleFinancial}, gate.asked)
	assert.Equal(t, journal.Filter{Text: "rent", Page: 1, PerPage: 7}, fin.journalFilter)
	assert.Equal(t, incoming.Filter{Query: "rent", Limit: 7}, fin.incomingFilter)
	assert.Equal(t, banking.Filter{Text: "rent", Page: 1, PerPage: 7}, fin.bankFilter)
	require.Len(t, result.JournalEntries, 1)
	require.Len(t, result.IncomingDocuments, 1)
	require.Len(t, result.BankTransactions, 1)
	assert.Equal(t, "INV-77", result.IncomingDocuments[0].Reference)
}

func TestGlobalSearch_financialKindsOffWithTheModule(t *testing.T) {
	p, s, c, o := emptyRepos()
	fin := &finRepos{}
	uc := appsearch.NewGlobalSearchUseCase(newMockGormDB(t), p, s, c, o).WithFinancial(&modules{on: false}, fin, incomingRepo{fin}, fin)

	result, err := uc.Execute(context.Background(), "rent", 0)

	require.NoError(t, err)
	assert.Zero(t, fin.calls)
	assert.Empty(t, result.JournalEntries)
	assert.Empty(t, result.BankTransactions)
}

func TestGlobalSearch_moduleCheckFails(t *testing.T) {
	p, s, c, o := emptyRepos()
	fin := &finRepos{}
	uc := appsearch.NewGlobalSearchUseCase(nil, p, s, c, o).WithFinancial(&modules{err: errors.New("db down")}, fin, incomingRepo{fin}, fin)
	_, err := uc.Execute(context.Background(), "rent", 0)
	assert.Error(t, err)
}
