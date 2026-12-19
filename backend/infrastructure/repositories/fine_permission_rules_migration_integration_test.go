//go:build integration

package repositories_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The #208 migration copies a grant of a renamed rule to its new rules
// (raising the grant's event), leaves a kept rule as it is (no sub-record
// rules added: never wider), and runs again without copying twice.
func TestFinePermissionRulesMigration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	groupWith := func(rules ...iamDomain.Rule) string {
		var id string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			g := &iamDomain.Group{ID: idgen.NewV4(), TenantID: tenant.IDFromContext(ctx), Name: "g-" + idgen.NewV4(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
			require.NoError(t, repositories.NewGroupRepo(db).Create(ctx, g))
			for _, r := range rules {
				require.NoError(t, repositories.NewGroupPermissionRepo(db).Assign(ctx, g.ID, r))
			}
			id = g.ID
			return nil
		}))
		return id
	}
	adds := groupWith("contacts.customers.shipping_addresses", "contacts.customers.delete")
	splits := groupWith("integrations.connections.update")
	kept := groupWith("contacts.customers.delete", "oms.invoices.update")

	raw, err := os.ReadFile("../db/migrations/20261219140000_fine_permission_rules.sql")
	require.NoError(t, err)
	up, _, _ := strings.Cut(strings.SplitN(string(raw), "-- +goose Up", 2)[1], "-- +goose Down")
	migrate := func() {
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(up).Error }))
	}
	rulesOf := func(group string) []string {
		var rules []string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			got, err := repositories.NewGroupPermissionRepo(db).ListByGroup(ctx, group)
			for _, r := range got {
				rules = append(rules, string(r))
			}
			return err
		}))
		return rules
	}
	events := func(group string) []string {
		var replaces []string
		require.NoError(t, db.Raw(`SELECT payload->'data'->>'replaces' FROM outbox_messages
			WHERE subject = 'iam.group_permission.assigned' AND payload->>'entity_id' = ?
			ORDER BY payload->'data'->>'rule'`, group).Scan(&replaces).Error)
		return replaces
	}

	migrate()
	migrate()

	assert.Equal(t, []string{
		"contacts.customer_shipping_addresses.create",
		"contacts.customers.delete",
		"contacts.customers.shipping_addresses",
	}, rulesOf(adds), "the renamed rule is copied; the old row stays; contacts.customers.delete gets no sub-record rules")
	assert.Equal(t, []string{"contacts.customers.shipping_addresses"}, events(adds), "one event per copied grant, even run twice")

	assert.Equal(t, []string{
		"integrations.connection_bol_override_variants.update",
		"integrations.connection_bol_overrides.update",
		"integrations.connection_bol_product_content.update",
		"integrations.connection_settings.update",
		"integrations.connection_sync_schedules.update",
		"integrations.connections.update",
	}, rulesOf(splits), "a rule split over several records is copied to each")
	assert.Len(t, events(splits), 5)

	assert.Equal(t, []string{"contacts.customers.delete", "oms.invoices.update"}, rulesOf(kept), "kept rules are not widened")
	assert.Empty(t, events(kept))

	var payload string
	require.NoError(t, db.Raw(`SELECT payload::text FROM outbox_messages WHERE payload->>'entity_id' = ? LIMIT 1`, adds).Scan(&payload).Error)
	assert.Contains(t, payload, `"actor": {"type": "system"}`)
	assert.Contains(t, payload, `"event": "iam.group_permission.assigned"`)
}
