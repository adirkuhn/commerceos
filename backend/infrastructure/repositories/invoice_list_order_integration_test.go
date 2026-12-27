//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"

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

// countingInvoices counts the invoices a service reads in full.
type countingInvoices struct {
	*repositories.InvoiceRepo
	full int
}

func (c *countingInvoices) List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error) {
	out, err := c.InvoiceRepo.List(ctx, f)
	c.full += len(out)
	return out, err
}

func (c *countingInvoices) ListByIDs(ctx context.Context, ids []string) ([]invoices.Invoice, error) {
	out, err := c.InvoiceRepo.ListByIDs(ctx, ids)
	c.full += len(out)
	return out, err
}

// seedInvoiceVolume saves n issued invoices of the tenant in ctx with 5.7
// lines each (some copied, three rates, prices with and without VAT), a
// partial payment on every third, a credit note on every hundredth, and
// one in 240 past its due date.
func seedInvoiceVolume(t *testing.T, ctx context.Context, gdb *gorm.DB, tenantID, prefix string, n int) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		exec(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, prices_include_tax, bill_to_name)
			SELECT ?, 'EUR', 'issued', ? || lpad(g::text, 5, '0'), DATE '2025-01-01' + g / 30,
				CASE WHEN g % 240 = 0 THEN DATE '2026-11-01' ELSE DATE '2026-12-31' END, g % 2 = 0, 'Customer ' || (g % 50)
			FROM generate_series(1, ?) g`, tenantID, prefix, n)
		exec(`WITH numbered AS (SELECT id, row_number() OVER (ORDER BY number) AS rn FROM invoices WHERE tenant_id = ?)
			INSERT INTO invoice_lines (tenant_id, invoice_id, position, quantity_milli, unit_price_minor, vat_rate_basis_points, net_minor, vat_minor)
			SELECT ?, i.id, k, 1000 + (k % 7) * 250, 100 + (k * 37) % 900, (ARRAY[0, 900, 2100])[1 + k % 3],
				CASE WHEN k % 4 = 0 THEN 1000 END, CASE WHEN k % 4 = 0 THEN 210 END
			FROM generate_series(0, ? - 1) k JOIN numbered i ON i.rn = k % ? + 1`, tenantID, tenantID, n*57/10, n)
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor)
			SELECT tenant_id, id, DATE '2026-11-20', 500 FROM invoices WHERE tenant_id = ? AND substr(number, 3)::int % 3 = 0`, tenantID)
		exec(`WITH credited AS (SELECT id, number FROM invoices WHERE tenant_id = ? AND substr(number, 3)::int % 100 = 1),
			notes AS (INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, credits_invoice_id)
				SELECT ?, 'EUR', 'issued', 'C' || number, DATE '2026-11-02', DATE '2026-11-02', id FROM credited RETURNING id)
			INSERT INTO invoice_lines (tenant_id, invoice_id, position, quantity_milli, unit_price_minor)
			SELECT ?, id, 0, -1000, 250 FROM notes`, tenantID, tenantID, tenantID)
		return nil
	}))
}

// TestInvoiceService_StatePageFastAtVolume: a list by payment state works
// the state out in the database and reads only the page in full (#300),
// as the app role, so RLS is in the plan.
func TestInvoiceService_StatePageFastAtVolume(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tenantID, ctx := newTestTenant()
	otherID, otherCtx := newTestTenant()
	n := volume(10000, 600)
	seedInvoiceVolume(t, ctx, gdb, tenantID, "V-", n)
	seedInvoiceVolume(t, otherCtx, gdb, otherID, "W-", n)
	require.NoError(t, gdb.Exec(`ANALYZE invoices; ANALYZE invoice_lines; ANALYZE invoice_payments`).Error)

	repo := &countingInvoices{InvoiceRepo: repositories.NewInvoiceRepo(app)}
	day := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	svc := appinvoices.NewService(app, repo, repositories.NewCustomerRepo(app), nil, repositories.NewVATCodeRepo(app),
		repositories.NewTenantSettingsRepo(app), repositories.NewOutboxRepository(app)).WithClock(func() time.Time { return day })

	overdue := n / 240
	var took []time.Duration
	for range 3 {
		repo.full = 0
		start := time.Now()
		list, total, err := svc.List(ctx, invoices.Filter{Page: 1, PerPage: 50}, invoices.StateOverdue)
		took = append(took, time.Since(start))
		require.NoError(t, err)
		assert.Equal(t, overdue, total)
		assert.Len(t, list, min(overdue, 50))
		assert.LessOrEqual(t, repo.full, 50, "at most a page read in full")
		for _, inv := range list {
			assert.Equal(t, tenantID, inv.TenantID)
		}
	}
	slices.Sort(took)
	t.Logf("state=overdue over %d invoices, %d lines: %v", n, n*57/10, took)
	// The plans below guard the speed; the clock only catches a query per
	// row or a scan far past the ~200ms the issue measured (GitHub issue 128).
	assertNotSlow(t, took[1], 200*time.Millisecond, "a state page over %d invoices, median of 3", n)

	repo.full = 0
	list, total, err := svc.List(ctx, invoices.Filter{Page: 2, PerPage: 50}, invoices.StateOpen)
	require.NoError(t, err)
	assert.Len(t, list, 50)
	assert.Greater(t, total, n/2)
	assert.Equal(t, 50, repo.full, "the page, no more")

	plans := queryPlans(t, ctx, app, func(ctx context.Context) error {
		_, _, err := repositories.NewInvoiceRepo(app).StatePage(ctx, invoices.Filter{PerPage: 50}, invoices.StateOverdue, day)
		return err
	})
	assertIndexCond(t, plans, "invoices")
	assertNoSeqScan(t, plans, "invoices", "invoice_lines", "invoice_payments")
}
