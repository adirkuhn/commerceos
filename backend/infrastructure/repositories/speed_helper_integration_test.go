//go:build integration

package repositories_test

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Speed at volume is guarded by the query plans, not by the clock: a plan
// does not change when the machine is busy, a duration does (GitHub issue
// 128). The clock only catches what a plan cannot show, such as a query per
// row, and only far past what the work takes on a quiet machine.

// slowFactor is how many times its usual duration work may take before
// assertNotSlow fails: a loaded CI runner or laptop takes a few times
// longer, a query per row or a scan of a big table takes orders longer.
const slowFactor = 10

// assertNotSlow fails when took is more than slowFactor times usual, the
// duration of the work on a quiet machine; it always logs how long it took.
func assertNotSlow(t *testing.T, took, usual time.Duration, msgAndArgs ...any) {
	t.Helper()
	t.Logf("took %s (usual under %s)", took, usual)
	assert.Less(t, took, slowFactor*usual, msgAndArgs...)
}

// queryPlans runs fn in a tenant transaction and returns the plans
// (EXPLAIN) of the distinct queries it read with through db. They are
// planned with sequential scans off: at test volume a scan may well be the
// cheaper plan, while what is guarded is that an index can serve the query
// at real volume. A table no index serves is still scanned, and shows.
func queryPlans(t *testing.T, ctx context.Context, db *gorm.DB, fn func(ctx context.Context) error) []string {
	t.Helper()
	var (
		mu   sync.Mutex
		seen = map[string]bool{}
		sqls []string
	)
	record := func(tx *gorm.DB) {
		q := tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...)
		head := strings.ToUpper(strings.TrimSpace(q))
		if !strings.HasPrefix(head, "SELECT") && !strings.HasPrefix(head, "WITH") {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if !seen[q] {
			seen[q] = true
			sqls = append(sqls, q)
		}
	}
	const name = "test:record_plans"
	require.NoError(t, db.Callback().Query().After("gorm:query").Register(name, record))
	require.NoError(t, db.Callback().Row().After("gorm:row").Register(name, record))
	err := tenant.WithTenant(ctx, db, fn)
	require.NoError(t, db.Callback().Query().Remove(name))
	require.NoError(t, db.Callback().Row().Remove(name))
	require.NoError(t, err)
	require.NotEmpty(t, sqls, "no query was read")

	plans := make([]string, 0, len(sqls))
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		if err := tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error; err != nil {
			return err
		}
		for _, q := range sqls {
			var lines []string
			if err := tx(ctx).Raw("EXPLAIN " + q).Scan(&lines).Error; err != nil {
				return err
			}
			plans = append(plans, q+"\n"+strings.Join(lines, "\n"))
		}
		return nil
	}))
	return plans
}

// assertNoSeqScan fails when any plan reads one of tables, the big ones,
// row by row from start to end instead of through an index.
func assertNoSeqScan(t *testing.T, plans []string, tables ...string) {
	t.Helper()
	for _, table := range tables {
		scan := regexp.MustCompile(`Seq Scan on ` + regexp.QuoteMeta(table) + `\b`)
		for _, p := range plans {
			assert.False(t, scan.MatchString(p), "a sequential scan of %s:\n%s", table, p)
		}
	}
}
