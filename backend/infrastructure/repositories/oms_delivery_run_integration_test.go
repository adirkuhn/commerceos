//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestSalesOrderRepo_Integration_DeliveryRun proves a delivery day's
// orders: booked for the day, or assigned to a courier for it -- with or
// without an appointment -- and the assignment's day wins over the
// booking's. An order still to be paid is on the run only when a courier
// has it. Read as the RLS-bound app role; another tenant's orders on the
// same day never show.
func TestSalesOrderRepo_Integration_DeliveryRun(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	tenantID, ctx := newTestTenant()
	otherID, otherCtx := newTestTenant()
	now := time.Now()
	date := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		require.NoError(t, err)
		return d
	}
	dec20, dec21, dec22 := date("2026-12-20"), date("2026-12-21"), date("2026-12-22")

	seed := func(ctx context.Context, tid string, orders []struct {
		number   string
		status   omsDomain.SalesOrderStatus
		booked   *time.Time
		assigned *time.Time
	}) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			w := &invDomain.Warehouse{TenantID: tid, Name: "W", Active: true, CreatedAt: now, UpdatedAt: now}
			if err := repositories.NewWarehouseRepo(db).Create(ctx, w); err != nil {
				return err
			}
			c, err := deliveriesDomain.NewCourier(tid, deliveriesDomain.CourierInput{Name: "Courier", Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR"})
			if err != nil {
				return err
			}
			if err := repositories.NewCourierRepo(db).Create(ctx, c); err != nil {
				return err
			}
			for _, spec := range orders {
				o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: w.ID, CurrencyCode: "EUR", Number: spec.number,
					Status: spec.status, OccurredAt: now, CreatedAt: now}
				if spec.booked != nil {
					o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: *spec.booked, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "12:00"}})
				}
				if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
					return err
				}
				if spec.assigned == nil {
					continue
				}
				a := deliveriesDomain.Assignment{TenantID: tid, SalesOrderID: o.ID, CourierID: c.ID, DeliveryDate: *spec.assigned,
					OrderNumber: spec.number, AssignedAt: now, UpdatedAt: now}
				if err := repositories.NewDeliveryAssignmentRepo(db).Upsert(ctx, &a); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	processing, awaiting := omsDomain.SalesOrderStatusProcessing, omsDomain.SalesOrderStatusAwaitingPayment
	type spec = struct {
		number   string
		status   omsDomain.SalesOrderStatus
		booked   *time.Time
		assigned *time.Time
	}
	seed(ctx, tenantID, []spec{
		{"booked-only", processing, &dec21, nil},
		{"assigned-no-appointment", processing, nil, &dec21},
		{"booked-and-assigned-same-day", processing, &dec21, &dec21},
		{"booked-20-assigned-21", processing, &dec20, &dec21},
		{"booked-21-assigned-22", processing, &dec21, &dec22},
		{"other-day", processing, &dec20, nil},
		{"awaiting-assigned", awaiting, nil, &dec21},
		{"awaiting-unassigned", awaiting, &dec21, nil},
		{"cancelled-assigned", omsDomain.SalesOrderStatusCancelled, nil, &dec21},
		{"unscheduled", processing, nil, nil},
	})
	seed(otherCtx, otherID, []spec{{"other-tenant", processing, &dec21, &dec21}})

	run := func(day time.Time) ([]string, int64) {
		t.Helper()
		var numbers []string
		var count int64
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			filter := omsDomain.ListSalesOrdersFilter{Limit: 50, DeliveryRun: &omsDomain.DeliveryRunFilter{
				Date: day, Status: deliveriesDomain.DeliverableStatuses(), AssignedStatus: deliveriesDomain.AssignedDeliverableStatuses(),
			}}
			orders, total, err := appRepo.List(ctx, filter)
			for _, o := range orders {
				numbers = append(numbers, o.Number)
			}
			count = total
			return err
		}))
		return numbers, count
	}

	got, total := run(dec21)
	assert.ElementsMatch(t, []string{"booked-only", "assigned-no-appointment", "booked-and-assigned-same-day", "booked-20-assigned-21", "awaiting-assigned"}, got,
		"each order once; the assignment's day wins; awaiting payment only when assigned")
	assert.EqualValues(t, 5, total)

	got, _ = run(dec20)
	assert.ElementsMatch(t, []string{"other-day"}, got, "an order moved to the 21st is no longer on its booked day")

	got, _ = run(dec22)
	assert.ElementsMatch(t, []string{"booked-21-assigned-22"}, got)
}
