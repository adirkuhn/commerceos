//go:build integration

package repositories_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261226130000 adds refund dispatch (#295, part 2). Refunds
// recorded before it are never sent by themselves: the open ones become
// "check by hand, never sent", the paid ones paid by hand. The job is
// seeded.
func TestMigrationRefundDispatch_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	mig := newMigrator(t, dsn)
	mig.DownTo(20261226120000)

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	insert := func(state string, paidOn any) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO sales_order_refunds (tenant_id, sales_order_id, line_item_id, item_name, quantity, amount_minor_units, currency_code, state, paid_on)
			SELECT tenant_id, id, ?, 'Product B', 1, 545, 'EUR', ?, ? FROM sales_orders WHERE id = ? RETURNING id`, lineID, state, paidOn, orderID).Scan(&id).Error)
		return id
	}
	open := insert("open", nil)
	paid := insert("paid", "2026-12-20")

	mig.UpTo(20261226130300)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	dispatch := func(id string) (state, outcome string) {
		require.NoError(t, db.Raw(`SELECT dispatch_state, check_outcome FROM sales_order_refunds WHERE id = ?`, id).Row().Scan(&state, &outcome))
		return state, outcome
	}
	state, outcome := dispatch(open)
	assert.Equal(t, "check_by_hand", state, "never sent by itself: staff may have paid it already")
	assert.Equal(t, "never_sent", outcome)
	state, outcome = dispatch(paid)
	assert.Equal(t, "paid_by_hand", state)
	assert.Equal(t, "", outcome)

	var pending int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM sales_order_refunds WHERE dispatch_state = 'pending'`).Row().Scan(&pending))
	assert.Zero(t, pending, "the migration sends nothing")

	var jobs int64
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM scheduled_jobs WHERE job_key = 'refund_dispatch'`).Row().Scan(&jobs))
	assert.Equal(t, int64(1), jobs)

	// A refund the previous release still records lands as never sent.
	legacy := insert("open", nil)
	state, outcome = dispatch(legacy)
	assert.Equal(t, "check_by_hand", state)
	assert.Equal(t, "never_sent", outcome)

	exec(`UPDATE sales_order_refunds SET state = 'dismissed', dispatch_state = 'not_needed' WHERE id = ?`, legacy)
	mig.DownTo(20261226120000)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var after string
	require.NoError(t, db.Raw(`SELECT state FROM sales_order_refunds WHERE id = ?`, legacy).Row().Scan(&after))
	assert.Equal(t, "open", after, "down keeps a dismissed refund, open")
}
