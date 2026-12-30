//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The packing queue's count must stay a cheap plan with a long order
// history: the #337 "changes waiting" check, correlated per order, made
// the planner price it at ~615,000 on 13k orders (production, 2026-12-29),
// above jit_above_cost (100,000), and each count spent ~480 ms compiling a
// query that runs in ~8 ms.
func TestSalesOrderRepo_Integration_PackingQueueCountStaysUnderJITCost(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orders := repositories.NewSalesOrderRepo(db)
	sessions := repositories.NewPackingSessionRepo(db)
	scans := repositories.NewPackScanRepo(db)

	var sql string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		old := omsDomain.SalesOrder{
			TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusCompleted, Fulfilled: true, OccurredAt: now, CreatedAt: now,
		}
		if err := orders.Create(ctx, &old); err != nil {
			return err
		}
		// Old orders: completed, never packed in CommerceOS.
		tx, _ := txctx.FromContext(ctx)
		if err := tx.Exec(`INSERT INTO sales_orders
			SELECT r.* FROM sales_orders s, generate_series(1, 5000) g,
				LATERAL jsonb_populate_record(NULL::sales_orders, to_jsonb(s) ||
					jsonb_build_object('id', gen_random_uuid(), 'number', 'OLD-' || g, 'external_order_id', 'OLD-' || g)) r
			WHERE s.id = ?`, old.ID).Error; err != nil {
			return err
		}
		// Packings, 5 open, the rest finished, 4 scans each (production:
		// 691 sessions, 6 open), copied in bulk from one.
		session := omsDomain.PackingSession{TenantID: tenant.IDFromContext(ctx), SalesOrderID: old.ID, Status: omsDomain.PackingSessionStatusInProgress, StartedAt: now}
		if err := sessions.Create(ctx, &session); err != nil {
			return err
		}
		scan := omsDomain.PackScan{TenantID: tenant.IDFromContext(ctx), SessionID: session.ID, SKUID: skuID, ActionType: omsDomain.PackScanActionPack, Quantity: 1, ScannedAt: now, ScannedBy: "user-1"}
		if err := scans.Create(ctx, &scan); err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO packing_sessions
			SELECT r.* FROM packing_sessions s, generate_series(1, 700) g,
				LATERAL jsonb_populate_record(NULL::packing_sessions, to_jsonb(s) || jsonb_build_object('id', gen_random_uuid(),
					'status', CASE WHEN g < 5 THEN 'in_progress' ELSE 'completed' END)) r
			WHERE s.id = ?`, session.ID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO pack_scans
			SELECT r.* FROM pack_scans c, packing_sessions ps, generate_series(1, 4) g,
				LATERAL jsonb_populate_record(NULL::pack_scans, to_jsonb(c) || jsonb_build_object('id', gen_random_uuid(), 'session_id', ps.id, 'scanned_by', 'user-' || g)) r
			WHERE c.id = ? AND ps.id <> ?`, scan.ID, session.ID).Error; err != nil {
			return err
		}
		var err error
		sql, err = orders.CountSQLForTest(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPacking: true})
		return err
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec("ANALYZE sales_orders, packing_sessions, pack_scans, sales_order_origins").Error)

	var plan string
	require.NoError(t, db.Raw("EXPLAIN (FORMAT JSON) "+sql).Scan(&plan).Error)
	var parsed []struct {
		Plan struct {
			TotalCost float64 `json:"Total Cost"`
		} `json:"Plan"`
	}
	require.NoError(t, json.Unmarshal([]byte(plan), &parsed))
	require.Len(t, parsed, 1)
	assert.Less(t, parsed[0].Plan.TotalCost, 100000.0, "estimated cost over jit_above_cost:\n%s", sql)
}
