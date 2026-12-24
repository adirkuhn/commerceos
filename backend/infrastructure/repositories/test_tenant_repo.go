package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// ErrNotATestTenant: Purge only ever removes a shop marked is_test.
var ErrNotATestTenant = errors.New("not a test tenant: only shops created by cmd/e2etenant can be purged")

// PurgeReport counts the rows a purge removed (or, in a dry run, would
// remove), per table.
type PurgeReport struct {
	Rows   int64
	Tables map[string]int64
}

// TestTenantRepo creates and purges throwaway shops for the end-to-end
// tests. It must run on a connection as the database owner: the is_test
// flag can only be set by the table owner (migration 309), and a purge
// switches the append-only triggers off for its own transaction.
type TestTenantRepo struct{ db *gorm.DB }

func NewTestTenantRepo(db *gorm.DB) *TestTenantRepo { return &TestTenantRepo{db: db} }

// Create makes the shop's settings row, marked as a test shop.
// timezone is the shop's IANA zone, or "" for a shop that has not chosen
// one yet (as a new shop starts).
func (r *TestTenantRepo) Create(ctx context.Context, tenantID, timezone string) error {
	return r.db.WithContext(ctx).Exec(
		`INSERT INTO tenant_settings (tenant_id, default_currency, default_tax_country, language, timezone, is_test)
		 VALUES (?, 'EUR', 'NL', 'en', ?, TRUE)`, tenantID, timezone).Error
}

// Purge deletes every row of a test shop from every table that has a
// tenant_id column (found at run time, so new tables are covered), its
// outbox messages, and finally its settings row. Inside the transaction
// session_replication_role is "replica", which turns off user triggers and
// foreign-key checks for this transaction only -- the books' append-only
// triggers would otherwise refuse, and since every row of the shop goes,
// no reference is left dangling. A dry run only counts.
func (r *TestTenantRepo) Purge(ctx context.Context, tenantID string, dryRun bool) (PurgeReport, error) {
	report := PurgeReport{Tables: map[string]int64{}}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('app.current_tenant', 'bypass_rls', true)`).Error; err != nil {
			return err
		}
		var flags []bool
		if err := tx.Raw(`SELECT is_test FROM tenant_settings WHERE tenant_id::text = ? FOR UPDATE`, tenantID).Scan(&flags).Error; err != nil {
			return err
		}
		if len(flags) != 1 || !flags[0] {
			return ErrNotATestTenant
		}
		if !dryRun {
			if err := tx.Exec(`SET LOCAL session_replication_role = replica`).Error; err != nil {
				return fmt.Errorf("disable triggers: %w", err)
			}
		}
		var tables []string
		if err := tx.Raw(`SELECT c.table_name FROM information_schema.columns c
			JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
			WHERE c.table_schema = 'public' AND c.column_name = 'tenant_id' AND t.table_type = 'BASE TABLE'
			  AND c.table_name <> 'tenant_settings'
			ORDER BY c.table_name`).Scan(&tables).Error; err != nil {
			return err
		}
		run := func(name, where string) error {
			n, err := purgeOrCount(tx, quoteIdent(name), where, tenantID, dryRun)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if n > 0 {
				report.Tables[name] += n
				report.Rows += n
			}
			return nil
		}
		for _, table := range tables {
			if err := run(table, `tenant_id::text = ?`); err != nil {
				return err
			}
		}
		if err := run("outbox_messages", `payload->>'tenant_id' = ?`); err != nil {
			return err
		}
		return run("tenant_settings", `tenant_id::text = ?`)
	})
	return report, err
}

func purgeOrCount(tx *gorm.DB, table, where, tenantID string, dryRun bool) (int64, error) {
	if dryRun {
		var n int64
		err := tx.Raw(`SELECT count(*) FROM `+table+` WHERE `+where, tenantID).Scan(&n).Error
		return n, err
	}
	res := tx.Exec(`DELETE FROM `+table+` WHERE `+where, tenantID)
	return res.RowsAffected, res.Error
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
