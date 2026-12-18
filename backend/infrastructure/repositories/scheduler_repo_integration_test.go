//go:build integration

package repositories_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestScheduledJobRepo_Integration_SeededRowsRoundTripAndRunNowWorks proves
// migration 085's seed rows exist and the repo's ListAll/FindByKey/
// RecordRunResult/TriggerNow round-trip against real Postgres -- no
// tenant_id/RLS on this table (see the migration's doc comment), so this
// runs under a plain SuperAdmin-wrapped transaction, same as every other
// cross-tenant repo call in this codebase.
func TestScheduledJobRepo_Integration_SeededRowsRoundTripAndRunNowWorks(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	adminCtx := tenant.WithSuperAdmin(context.Background())
	repo := repositories.NewScheduledJobRepo(db)

	err := tenant.WithTenant(adminCtx, db, func(ctx context.Context) error {
		jobs, err := repo.ListAll(ctx)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(jobs), 3, "migration 085 seeds 3 rows")

		job, err := repo.FindByKey(ctx, "expired_batches")
		require.NoError(t, err)
		require.True(t, job.Enabled)
		require.Equal(t, 1, job.IntervalMinutes)

		ranAt := time.Now().Truncate(time.Second)
		nextRunAt := ranAt.Add(time.Minute)
		require.NoError(t, repo.RecordRunResult(ctx, "expired_batches", ranAt, "success", "", nextRunAt))

		updated, err := repo.FindByKey(ctx, "expired_batches")
		require.NoError(t, err)
		require.Equal(t, "success", updated.LastRunStatus)
		require.NotNil(t, updated.LastRunAt)
		require.WithinDuration(t, ranAt, *updated.LastRunAt, time.Second)

		require.NoError(t, repo.TriggerNow(ctx, "expired_batches"))
		triggered, err := repo.FindByKey(ctx, "expired_batches")
		require.NoError(t, err)
		require.WithinDuration(t, time.Now(), triggered.NextRunAt, 5*time.Second)

		return nil
	})
	require.NoError(t, err)
}

// TestScheduledJobRepo_Integration_TwoSchedulersClaimAJobOnce: two
// schedulers polling at the same moment never both get the same due job,
// and a claimed job is not due again until its interval passed.
func TestScheduledJobRepo_Integration_TwoSchedulersClaimAJobOnce(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	adminCtx := tenant.WithSuperAdmin(context.Background())
	repo := repositories.NewScheduledJobRepo(db)
	require.NoError(t, tenant.WithTenant(adminCtx, db, func(ctx context.Context) error {
		return repo.TriggerNow(ctx, "expired_batches")
	}))
	now := time.Now().Add(time.Second)

	claims := make(chan []string, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var keys []string
			err := tenant.WithTenant(adminCtx, db, func(ctx context.Context) error {
				jobs, err := repo.ClaimDue(ctx, now)
				for _, j := range jobs {
					keys = append(keys, j.JobKey)
				}
				return err
			})
			assert.NoError(t, err)
			claims <- keys
		}()
	}
	wg.Wait()
	close(claims)

	got := 0
	for keys := range claims {
		if slices.Contains(keys, "expired_batches") {
			got++
		}
	}
	assert.Equal(t, 1, got, "claimed by exactly one scheduler")

	require.NoError(t, tenant.WithTenant(adminCtx, db, func(ctx context.Context) error {
		again, err := repo.ClaimDue(ctx, now)
		for _, j := range again {
			assert.NotEqual(t, "expired_batches", j.JobKey, "not due again within its interval")
		}
		return err
	}))
}
