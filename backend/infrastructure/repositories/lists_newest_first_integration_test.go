//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Documents saved oldest-last (as an import saves them) still list by
// their own date, newest first; one without a date yet comes first.
func TestIncomingDocumentRepo_ListsNewestDocumentFirst(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, d := range []struct{ ref, date string }{{"march", "2026-03-01"}, {"january", "2026-01-05"}, {"undated", ""}, {"older", "2025-11-30"}} {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO incoming_documents (tenant_id, kind, status, currency, reference, document_date)
				VALUES (?, 'purchase_invoice', 'draft', 'EUR', ?, NULLIF(?, '')::date)`, tenantID, d.ref, d.date).Error)
		}
		list, err := repo.List(ctx, incoming.Filter{})
		require.NoError(t, err)
		refs := make([]string, len(list))
		for i, d := range list {
			refs[i] = d.Reference
		}
		assert.Equal(t, []string{"undated", "march", "january", "older"}, refs)
		return nil
	}))
}

func TestFixedAssetRepo_ListsNewestPurchaseFirst(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewFixedAssetRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		acct := func(code string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, ?, ?, 'fixed_assets') RETURNING id`,
				tenantID, code, "Account "+code).Scan(&id).Error)
			return id
		}
		asset, dep, exp := acct("0100"), acct("0110"), acct("4900")
		for _, a := range []struct{ name, date string }{{"Laptop", "2025-04-10"}, {"Van", "2026-02-01"}, {"Desk", "2024-09-15"}} {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO fixed_assets (tenant_id, name, asset_account_id, depreciation_account_id, expense_account_id,
				purchase_date, cost_minor, life_months, start_month) VALUES (?, ?, ?, ?, ?, ?::date, 100000, 60, date_trunc('month', ?::date)::date)`,
				tenantID, a.name, asset, dep, exp, a.date, a.date).Error)
		}
		list, err := repo.List(ctx, assets.Filter{})
		require.NoError(t, err)
		names := make([]string, len(list))
		for i, a := range list {
			names[i] = a.Name
		}
		assert.Equal(t, []string{"Van", "Laptop", "Desk"}, names)
		return nil
	}))
}
