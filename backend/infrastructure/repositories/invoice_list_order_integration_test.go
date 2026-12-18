//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func numbers(list []invoices.Invoice) []string {
	out := make([]string, len(list))
	for i, inv := range list {
		out[i] = inv.Number
	}
	return out
}

// An import saves the newest invoices first, so the time a row was saved
// says nothing about its age: the list goes by the invoice date.
func TestInvoiceRepo_ListsNewestInvoiceFirstAndPages(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		// Saved oldest-last, like a Moneybird import.
		for _, inv := range []struct{ number, date string }{
			{"2026-0003", "2026-03-01"}, {"2026-0002", "2026-02-01"}, {"2026-0010", "2026-02-01"}, {"2025-0001", "2025-12-31"},
		} {
			require.NoError(t, tx(ctx).Exec(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date)
				VALUES (?, 'EUR', 'issued', ?, ?::date, ?::date + 14)`, tenantID, inv.number, inv.date, inv.date).Error)
		}
		require.NoError(t, repo.Create(ctx, &invoices.Invoice{TenantID: tenantID, Status: invoices.Draft, Currency: "EUR", Language: "en",
			CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), UpdatedAt: time.Now()}))

		all, err := repo.List(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Equal(t, []string{"", "2026-0003", "2026-0010", "2026-0002", "2025-0001"}, numbers(all), "drafts first, then by date and number")

		page, err := repo.List(ctx, invoices.Filter{Page: 2, PerPage: 2})
		require.NoError(t, err)
		assert.Equal(t, []string{"2026-0010", "2026-0002"}, numbers(page))
		last, err := repo.List(ctx, invoices.Filter{Page: 3, PerPage: 2})
		require.NoError(t, err)
		assert.Equal(t, []string{"2025-0001"}, numbers(last))

		total, err := repo.Count(ctx, invoices.Filter{})
		require.NoError(t, err)
		assert.Equal(t, 5, total)
		issued, err := repo.Count(ctx, invoices.Filter{Status: invoices.Issued, Query: "2026"})
		require.NoError(t, err)
		assert.Equal(t, 3, issued, "counts with the same filter as the list")
		return nil
	}))
}

// TestInvoiceRepo_PageFastAtVolume guards the plan of the invoice list: a
// page and its count read only the shop's own invoices, through the
// tenant's index, even with other shops' invoices next to them. It runs as
// the app role, so RLS is in the plan: its policy alone can't use the
// index.
func TestInvoiceRepo_PageFastAtVolume(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	repo := repositories.NewInvoiceRepo(app)
	tenantID, ctx := newTestTenant()
	otherID, otherCtx := newTestTenant()
	n := volume(7000, 600)

	seed := func(ctx context.Context, tenantID, prefix string) {
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			return tx(ctx).Exec(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date)
				SELECT ?, 'EUR', 'issued', ? || lpad(g::text, 5, '0'), DATE '2020-01-01' + g / 4, DATE '2020-01-15' + g / 4
				FROM generate_series(1, ?) g`, tenantID, prefix, n).Error
		}))
	}
	seed(ctx, tenantID, "T-")
	seed(otherCtx, otherID, "U-")

	start := time.Now()
	for page := 1; page <= 10; page++ {
		require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
			list, err := repo.List(ctx, invoices.Filter{Page: page, PerPage: 50})
			require.NoError(t, err)
			require.Len(t, list, 50)
			if page == 1 {
				assert.Equal(t, fmt.Sprintf("T-%05d", n), list[0].Number)
			}
			total, err := repo.Count(ctx, invoices.Filter{})
			require.NoError(t, err)
			assert.Equal(t, n, total)
			return nil
		}))
	}
	assertNotSlow(t, time.Since(start), 750*time.Millisecond, "10 pages with their count over %d invoices", n)

	plans := queryPlans(t, ctx, app, func(ctx context.Context) error {
		if _, err := repo.List(ctx, invoices.Filter{Page: 3, PerPage: 50}); err != nil {
			return err
		}
		if _, err := repo.List(ctx, invoices.Filter{PerPage: 50, Status: invoices.Issued, Query: "T-"}); err != nil {
			return err
		}
		_, err := repo.Count(ctx, invoices.Filter{})
		return err
	})
	assertIndexCond(t, plans, "invoices")
}
