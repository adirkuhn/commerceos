//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

func TestLineUsageRepo_MostUsedFirst(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLineUsageRepo(db)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		id := func(q string, args ...any) string {
			var out string
			require.NoError(t, tx.Raw(q, args...).Scan(&out).Error, q)
			return out
		}
		code := func(name, kind string, active bool) string {
			return id(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points, active) VALUES (?, ?, ?, 900, ?) RETURNING id`, tenantID, name, kind, active)
		}
		low, high, zero, old, inactive := code("9%", "sales", true), code("21%", "sales", true), code("0%", "sales", true), code("6%", "sales", true), code("5%", "sales", false)
		catering := id(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '8100', 'Catering', 'revenue') RETURNING id`, tenantID)
		invoice := func(created time.Time, credits *string) string {
			return id(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name, created_at, credits_invoice_id)
				VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld', ?, ?) RETURNING id`, tenantID, created, credits)
		}
		line := func(invoiceID, vatID string, category *string) {
			require.NoError(t, tx.Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_code_id, ledger_account_id)
				VALUES (?, ?, 0, 'x', 1000, 100, ?, ?)`, tenantID, invoiceID, vatID, category).Error)
		}
		recent := invoice(now, nil)
		line(recent, low, nil)
		line(recent, low, nil)
		line(recent, low, &catering)
		line(recent, low, &catering)
		line(recent, high, &catering)
		line(recent, zero, nil)
		line(recent, inactive, nil)
		line(recent, inactive, nil)
		line(recent, inactive, nil)
		line(invoice(now.AddDate(-2, 0, 0), nil), old, nil)
		note := invoice(now, &recent)
		for range 5 {
			line(note, zero, &catering)
		}
		quote := id(`INSERT INTO quotes (tenant_id, reference_text, quote_date) VALUES (?, 'Catering', CURRENT_DATE) RETURNING id`, tenantID)
		require.NoError(t, tx.Exec(`INSERT INTO quote_lines (quote_id, tenant_id, position, description, quantity, unit_price_minor_units, vat_code_id)
			VALUES (?, ?, 0, 'Lunch', 1, 100, ?), (?, ?, 1, 'Dinner', 1, 100, ?)`, quote, tenantID, high, quote, tenantID, high).Error)

		got, err := repo.MostUsed(ctx, now.AddDate(-1, 0, 0), 3)

		require.NoError(t, err)
		assert.Equal(t, []string{low, high, zero}, got.VATCodeIDs,
			"counted over invoices and quotes; inactive codes, old documents and credit notes left out")
		assert.Equal(t, []string{"", catering}, got.CategoryIDs, "no category is the sales account")
		return nil
	}))
}
