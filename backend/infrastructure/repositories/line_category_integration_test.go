//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// revenueAndExpense makes one revenue and one expense account.
func revenueAndExpense(t *testing.T, ctx context.Context, repo *repositories.LedgerRepo, tenantID string) (revenue, expense string) {
	t.Helper()
	accounts := []ledger.Account{
		{TenantID: tenantID, Code: "8100", Name: "Sales of services", Type: ledger.Revenue},
		{TenantID: tenantID, Code: "4000", Name: "Rent", Type: ledger.Expenses},
	}
	require.NoError(t, repo.CreateAll(ctx, accounts))
	return accounts[0].ID, accounts[1].ID
}

func TestLineCategory_Integration_quoteLines(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewQuoteRepo(db)
	vatID := salesCode(t, db, ctx, "9% VAT", 900)

	var id, expense string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var revenue string
		revenue, expense = revenueAndExpense(t, ctx, repositories.NewLedgerRepo(db), tenantID)
		line := quoteLine(2, 500)
		line.VATCodeID, line.LedgerAccountID = &vatID, &revenue
		q := newQuote(t, tenantID, "Catering", line)
		if err := repo.Create(ctx, q); err != nil {
			return err
		}
		id = q.ID
		got, err := repo.FindByID(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, vatID, *got.Lines[0].VATCodeID, "a product line keeps its own VAT code")
		assert.Equal(t, revenue, *got.Lines[0].LedgerAccountID)
		return nil
	}))

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		line := quoteLine(1, 100)
		line.LedgerAccountID = &expense
		return repo.Create(ctx, newQuote(t, tenantID, "Rent", line))
	})
	assert.ErrorIs(t, err, ledger.ErrNotRevenue)
}

func TestLineCategory_Integration_invoiceLines(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(db)
	tenantID, ctx := newTestTenant()

	var expense string
	draft := func(account *string) *invoices.Invoice {
		return &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
			BillTo:    invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:     []invoices.Line{{Description: "Consulting", QuantityMilli: 1000, UnitPriceMinor: 5000, LedgerAccountID: account}},
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var revenue string
		revenue, expense = revenueAndExpense(t, ctx, repositories.NewLedgerRepo(db), tenantID)
		inv := draft(&revenue)
		require.NoError(t, repo.Create(ctx, inv))
		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Equal(t, revenue, *got.Lines[0].LedgerAccountID)
		return nil
	}))

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, draft(&expense)) })
	assert.ErrorIs(t, err, ledger.ErrNotRevenue)
}
