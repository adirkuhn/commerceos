//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An invoice an order rule issued without recording its order's payment
// (#121) is listed, and counted on the Today page, until it has a payment
// or is credited.
func TestInvoiceRepo_RulePaymentFailedListsWhatARuleCouldNotSettle(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	counts := repositories.NewFinancialOverviewRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tid)
		n := 0
		// issued makes an issued invoice of a new order whose rule failed
		// at step (none: no failure).
		issued := func(step string) *invoices.Invoice {
			n++
			var orderID string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, number, warehouse_id, currency_code, status, total_minor_units, occurred_at, created_at, updated_at)
				VALUES (?, ?, ?, 'EUR', 'completed', 12100, NOW(), NOW(), NOW()) RETURNING id`, tid, "CO-"+string(rune('0'+n)), warehouseID).Scan(&orderID).Error)
			inv := &invoices.Invoice{TenantID: tid, Status: invoices.Draft, Currency: "EUR", Language: "en", PaymentTermDays: 14, SalesOrderID: &orderID,
				BillTo:    invoices.BillTo{Name: "Jan Voorbeeld"},
				Lines:     []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
				CreatedAt: day, UpdatedAt: day}
			require.NoError(t, repo.Create(ctx, inv))
			require.NoError(t, inv.Issue("2026-000"+string(rune('0'+n)), day))
			require.NoError(t, repo.Update(ctx, inv))
			if step != "" {
				require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_order_activities (tenant_id, sales_order_id, user_id, activity_type, summary, metadata)
					VALUES (?, ?, gen_random_uuid(), 'invoice_rule_failed', 'Rule could not finish', jsonb_build_object('step', ?::text, 'invoice_id', ?::text))`,
					tid, orderID, step, inv.ID).Error)
			}
			return inv
		}
		unsettled := issued("payment")
		paidLater := issued("payment")
		credited := issued("payment")
		issued("email")
		issued("")

		p, err := paidLater.NewPayment(day, 12100, "bank", day)
		require.NoError(t, err)
		require.NoError(t, repo.AddPayment(ctx, &p))
		note, err := credited.CreditNote()
		require.NoError(t, err)
		note.CreatedAt, note.UpdatedAt = day, day
		require.NoError(t, repo.Create(ctx, &note))
		require.NoError(t, note.Issue("2026-0099", day))
		require.NoError(t, repo.Update(ctx, &note))

		list, err := repo.List(ctx, invoices.Filter{RulePaymentFailed: true})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, unsettled.ID, list[0].ID)
		total, err := repo.Count(ctx, invoices.Filter{RulePaymentFailed: true})
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		got, err := counts.RulePaymentFailed(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, got, "the Today page counts the same")
		return nil
	}))
}
