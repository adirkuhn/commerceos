//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// TestInvoiceRepo_StatePageReadsTheShopsCreditNotesThroughItsOwnIndex: the
// state page reads the shop's issued credit notes. The only index on credit
// notes used to be on credits_invoice_id alone, so the planner could pick
// it and walk every shop's credit notes with the tenant as a filter (seen
// as a flaky TestInvoiceService_StatePageFastAtVolume). A partial index led
// by the tenant gives that read the tenant as its index condition.
func TestInvoiceRepo_StatePageReadsTheShopsCreditNotesThroughItsOwnIndex(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tenantID, ctx := newTestTenant()
	otherID, otherCtx := newTestTenant()
	n := volume(10000, 600)
	seedInvoiceVolume(t, ctx, gdb, tenantID, "V-", n)
	seedInvoiceVolume(t, otherCtx, gdb, otherID, "W-", n)
	require.NoError(t, gdb.Exec(`ANALYZE invoices`).Error)

	day := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	plans := queryPlans(t, ctx, app, func(ctx context.Context) error {
		_, _, err := repositories.NewInvoiceRepo(app).StatePage(ctx, invoices.Filter{PerPage: 50}, invoices.StateOverdue, day)
		return err
	})

	var notes []string
	for _, p := range plans {
		if strings.Contains(p, "credits_invoice_id IS NOT NULL") {
			notes = append(notes, p)
		}
	}
	require.NotEmpty(t, notes, "the state page reads the shop's credit notes")
	assertIndexCond(t, notes, "invoices")
}

// A partial index walked whole shows its own predicate as the Recheck Cond
// of a bitmap scan: that reads every shop's rows, so it is no condition.
func TestIndexCondMisses_APartialIndexPredicateIsNoCondition(t *testing.T) {
	t.Parallel()
	plan := `SELECT id FROM invoices WHERE tenant_id = 'x' AND credits_invoice_id IS NOT NULL
Bitmap Heap Scan on invoices  (cost=8.20..29.22 rows=3 width=49)
  Recheck Cond: (credits_invoice_id IS NOT NULL)
  Filter: ((tenant_id = 'x'::uuid) AND (status = 'issued'::text))
  ->  Bitmap Index Scan on invoices_credits_idx  (cost=0.00..8.20 rows=12 width=0)`
	assert.Len(t, indexCondMisses([]string{plan}, "invoices"), 1)

	byTenant := `SELECT id FROM invoices WHERE tenant_id = 'x' AND credits_invoice_id IS NOT NULL
Bitmap Heap Scan on invoices  (cost=4.20..12.22 rows=3 width=49)
  Recheck Cond: ((tenant_id = 'x'::uuid) AND (status = 'issued'::text) AND (credits_invoice_id IS NOT NULL))
  ->  Bitmap Index Scan on invoices_tenant_credit_notes_idx  (cost=0.00..4.20 rows=3 width=0)
        Index Cond: ((tenant_id = 'x'::uuid) AND (status = 'issued'::text))`
	assert.Empty(t, indexCondMisses([]string{byTenant}, "invoices"))
}
