//go:build integration

package repositories_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 905 adds custom carriers and shipping-method mappings, and
// turns every own-delivery method into a mapping to the Own carrier
// through the internal provider; down drops them again.
func TestMigration905_Integration_ownDeliveryBecomesMappings(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	mig := newMigrator(t, dsn)
	mig.DownTo(904)

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	scalar := func(q string, args ...any) int64 {
		var n int64
		require.NoError(t, db.Raw(q, args...).Scan(&n).Error, q)
		return n
	}
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO delivery_settings (tenant_id, own_delivery_methods) VALUES (?, ARRAY['cb_frozen_delivery', 'local_pickup_van', ' '])`, tid)

	mig.UpTo(905)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	assert.Equal(t, int64(2), scalar(`SELECT count(*) FROM shipping_method_mappings
		WHERE tenant_id = ? AND carrier = 'own' AND providers = ARRAY['internal']`, tid), "blank methods are skipped")
	assert.Equal(t, int64(1), scalar(`SELECT count(*) FROM shipping_method_mappings WHERE tenant_id = ? AND shipping_method = 'cb_frozen_delivery'`, tid))
	assert.Equal(t, int64(2), scalar(`SELECT cardinality(own_delivery_methods) - 1 FROM delivery_settings WHERE tenant_id = ?`, tid), "old list stays for a rollback")
	assert.Error(t, db.Exec(`INSERT INTO shipping_method_mappings (tenant_id, shipping_method, carrier, providers) VALUES (?, 'x', 'dpd', '{}')`, tid).Error, "needs a provider")
	assert.Equal(t, int64(2), scalar(`SELECT count(*) FROM pg_policies WHERE tablename IN ('shipping_carriers', 'shipping_method_mappings') AND policyname = 'tenant_isolation'`))

	mig.DownTo(904)
	assert.Zero(t, scalar(`SELECT count(*) FROM information_schema.tables WHERE table_name IN ('shipping_carriers', 'shipping_method_mappings')`))
	assert.Zero(t, scalar(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'shipping_preferences' AND column_name = 'disabled_providers'`))
}
