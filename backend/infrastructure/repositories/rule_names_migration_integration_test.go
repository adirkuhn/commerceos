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

// The #224 migration copies a grant of a noun-ending rule to its
// <parent>_<child>.create name, and the bulk delete of sent emails to their
// delete rule, raising the grant's event once, also when run twice.
func TestRuleNamesEndInAChangeMigration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	var group string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		g := &iamDomain.Group{ID: idgen.NewV4(), TenantID: tenant.IDFromContext(ctx), Name: "g-" + idgen.NewV4(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, repositories.NewGroupRepo(db).Create(ctx, g))
		for _, r := range []iamDomain.Rule{"pms.products.variants", "oms.sent_emails.bulk_delete", "pms.products.create"} {
			require.NoError(t, repositories.NewGroupPermissionRepo(db).Assign(ctx, g.ID, r))
		}
		group = g.ID
		return nil
	}))

	raw, err := os.ReadFile("../db/migrations/20261219200000_rule_names_end_in_a_change.sql")
	require.NoError(t, err)
	up, _, _ := strings.Cut(strings.SplitN(string(raw), "-- +goose Up", 2)[1], "-- +goose Down")
	migrate := func() {
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(up).Error }))
	}
	migrate()
	migrate()

	var rules []string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := repositories.NewGroupPermissionRepo(db).ListByGroup(ctx, group)
		for _, r := range got {
			rules = append(rules, string(r))
		}
		return err
	}))
	assert.Equal(t, []string{
		"oms.sent_emails.bulk_delete",
		"oms.sent_emails.delete",
		"pms.product_variants.create",
		"pms.products.create",
		"pms.products.variants",
	}, rules, "renamed rules are copied, the old rows stay, a kept rule is left alone")

	var replaces []string
	require.NoError(t, db.Raw(`SELECT payload->'data'->>'replaces' FROM outbox_messages
		WHERE subject = 'iam.group_permission.assigned' AND payload->>'entity_id' = ?
		ORDER BY payload->'data'->>'rule'`, group).Scan(&replaces).Error)
	assert.Equal(t, []string{"oms.sent_emails.bulk_delete", "pms.products.variants"}, replaces, "one event per copied grant, even run twice")
}
