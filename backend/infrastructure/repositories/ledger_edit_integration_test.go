//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestLedgerRepo_EditArchiveRestoreAndDelete(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, db, ctx, tid)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a, err := repo.Get(ctx, c.rent)
		require.NoError(t, err)
		a.Code, a.Name, a.Type = "4010", "Rent and lease", ledger.CostOfSales
		require.NoError(t, repo.Update(ctx, a))
		got, err := repo.Get(ctx, c.rent)
		require.NoError(t, err)
		assert.Equal(t, "4010", got.Code)
		assert.Equal(t, "Rent and lease", got.Name)
		assert.Equal(t, ledger.CostOfSales, got.Type)
		assert.False(t, got.Archived())

		at := time.Now().UTC().Truncate(time.Second)
		require.NoError(t, repo.SetArchived(ctx, c.rent, &at))
		got, err = repo.Get(ctx, c.rent)
		require.NoError(t, err)
		require.NotNil(t, got.ArchivedAt)
		assert.True(t, got.ArchivedAt.Equal(at))
		list, err := repo.List(ctx)
		require.NoError(t, err)
		assert.Len(t, list, 4, "an archived account is still listed")
		require.NoError(t, repo.SetArchived(ctx, c.rent, nil))
		got, err = repo.Get(ctx, c.rent)
		require.NoError(t, err)
		assert.False(t, got.Archived())

		var linked int64
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, '1', 'ledger_account', '9', ?)`, tid, c.rent).Error)
		require.NoError(t, repo.Delete(ctx, c.rent))
		_, err = repo.Get(ctx, c.rent)
		assert.ErrorIs(t, err, ledger.ErrAccountNotFound)
		require.NoError(t, tx(ctx).Raw(`SELECT count(*) FROM moneybird_import_links WHERE target_id = ?`, c.rent).Scan(&linked).Error)
		assert.Zero(t, linked, "an import run again brings a deleted account back")

		assert.ErrorIs(t, repo.Update(ctx, ledger.Account{ID: c.rent, Code: "1", Name: "x", Type: ledger.Expenses}), ledger.ErrAccountNotFound)
		assert.ErrorIs(t, repo.SetArchived(ctx, c.rent, nil), ledger.ErrAccountNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, c.rent), ledger.ErrAccountNotFound)
		return nil
	}))
}

func TestLedgerRepo_ANumberIsTakenOncePerShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, db, ctx, tid)

	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a, err := repo.Get(ctx, c.rent)
		require.NoError(t, err)
		a.Code = "8000"
		return repo.Update(ctx, a)
	})
	assert.ErrorIs(t, err, ledger.ErrAccountCodeTaken)

	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repo.CreateAll(ctx, []ledger.Account{{TenantID: tid, Code: "1100", Name: "Again", Type: ledger.Expenses}})
	})
	assert.ErrorIs(t, err, ledger.ErrAccountCodeTaken)

	other, octx := newTestTenant()
	require.NoError(t, tenant.WithTenant(octx, db, func(ctx context.Context) error {
		return repo.CreateAll(ctx, []ledger.Account{{TenantID: other, Code: "1100", Name: "Bank", Type: ledger.LiquidAssets}})
	}), "another shop may use the same number")
}

func TestLedgerRepo_UsageSeesEveryKindOfReference(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, db, ctx, tid)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var entryID, supplierID string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', '2026-01-01') RETURNING id`, tid).Scan(&entryID).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 100), (?, ?, 1, ?, -100)`,
			tid, entryID, c.bank, tid, entryID, c.sales).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Example Shop B.V.') RETURNING id`, tid).Scan(&supplierID).Error)
		// The recognition memory would go with the account (ON DELETE
		// CASCADE), so it counts as use too.
		require.NoError(t, tx(ctx).Exec(`INSERT INTO supplier_memories (tenant_id, supplier_id, kind, description_key, ledger_account_id) VALUES (?, ?, 'receipt', 'coffee', ?)`,
			tid, supplierID, c.rent).Error)

		u, err := repo.Usage(ctx, []string{c.bank, c.sales, c.vat, c.rent})
		require.NoError(t, err)
		assert.Equal(t, ledger.Usage{Booked: true, Used: true}, u[c.bank])
		assert.Equal(t, ledger.Usage{Booked: true, Used: true}, u[c.sales])
		assert.Equal(t, ledger.Usage{Used: true}, u[c.rent], "rent only has a recognition memory")
		_, vatUsed := u[c.vat]
		assert.False(t, vatUsed)

		empty, err := repo.Usage(ctx, nil)
		require.NoError(t, err)
		assert.Empty(t, empty)
		return nil
	}))
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Delete(ctx, c.bank) })
	assert.ErrorIs(t, err, ledger.ErrAccountInUse, "the journal keeps a booked account")
}

func TestLedgerRepo_TenantsCannotEditEachOthersAccounts(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLedgerRepo(db)
	tidA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	var id string
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		list := []ledger.Account{{TenantID: tidA, Code: "4000", Name: "Rent", Type: ledger.Expenses}}
		require.NoError(t, repo.CreateAll(ctx, list))
		id = list[0].ID
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.Get(ctx, id)
		assert.ErrorIs(t, err, ledger.ErrAccountNotFound)
		assert.ErrorIs(t, repo.Update(ctx, ledger.Account{ID: id, Code: "1", Name: "x", Type: ledger.Expenses}), ledger.ErrAccountNotFound)
		assert.ErrorIs(t, repo.SetArchived(ctx, id, nil), ledger.ErrAccountNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, id), ledger.ErrAccountNotFound)
		u, err := repo.Usage(ctx, []string{id})
		require.NoError(t, err)
		assert.Empty(t, u)
		return nil
	}))
}

// TestLedgerRepo_UsageFastAtVolume guards the plan of the usage read: a
// big journal and big line tables with a few accounts in them are probed
// through their indexes, not scanned per account.
func TestLedgerRepo_UsageFastAtVolume(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewLedgerRepo(db)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, db, ctx, tid)
	n, accounts := volume(30000, 500), 300

	var ids []string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		if err := tx(ctx).Exec(`WITH e AS (
				INSERT INTO journal_entries (tenant_id, kind, entry_date)
				SELECT ?, 'manual', DATE '2025-01-01' + (g % 730) FROM generate_series(1, ?) g
				RETURNING id)
			INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor)
			SELECT ?, e.id, p.pos, CASE p.pos WHEN 0 THEN ?::uuid ELSE ?::uuid END, CASE p.pos WHEN 0 THEN 1000 ELSE -1000 END
			FROM e CROSS JOIN (VALUES (0), (1)) p(pos)`, tid, n, tid, c.bank, c.sales).Error; err != nil {
			return err
		}
		if err := tx(ctx).Exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position)
			SELECT ?, 'X' || g, 'Account ' || g, 'expenses', 10 + g FROM generate_series(1, ?) g`, tid, accounts).Error; err != nil {
			return err
		}
		if err := tx(ctx).Exec(`ANALYZE journal_lines`).Error; err != nil {
			return err
		}
		return tx(ctx).Raw(`SELECT id::text FROM ledger_accounts`).Scan(&ids).Error
	}))

	plans := queryPlans(t, ctx, db, func(ctx context.Context) error {
		_, err := repo.Usage(ctx, ids)
		return err
	})
	assertNoSeqScan(t, plans, "journal_lines")

	start := time.Now()
	var u map[string]ledger.Usage
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		u, err = repo.Usage(ctx, ids)
		return err
	}))
	assertNotSlow(t, time.Since(start), 300*time.Millisecond, "usage of %d accounts over %d journal entries", len(ids), n)
	assert.Len(t, u, 2)
}
