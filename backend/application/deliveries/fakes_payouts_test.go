package deliveries_test

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

var fixedNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func clock() time.Time { return fixedNow }

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func intp(v int) *int { return &v }

type fakeCourierRepo struct {
	byID    map[string]*deliveriesDomain.Courier
	deleted []string
	nextID  int
}

func newFakeCourierRepo(cs ...*deliveriesDomain.Courier) *fakeCourierRepo {
	f := &fakeCourierRepo{byID: map[string]*deliveriesDomain.Courier{}}
	for _, c := range cs {
		f.byID[c.ID] = c
	}
	return f
}

func (f *fakeCourierRepo) List(context.Context) ([]deliveriesDomain.Courier, error) {
	var out []deliveriesDomain.Courier
	for _, c := range f.byID {
		out = append(out, *c)
	}
	return out, nil
}

func (f *fakeCourierRepo) Get(_ context.Context, id string) (*deliveriesDomain.Courier, error) {
	c, ok := f.byID[id]
	if !ok {
		return nil, deliveriesDomain.ErrCourierNotFound
	}
	cp := *c
	return &cp, nil
}

func (f *fakeCourierRepo) Create(_ context.Context, c *deliveriesDomain.Courier) error {
	f.nextID++
	c.ID = "c-new"
	f.byID[c.ID] = c
	return nil
}

func (f *fakeCourierRepo) Update(_ context.Context, c *deliveriesDomain.Courier) error {
	f.byID[c.ID] = c
	return nil
}

func (f *fakeCourierRepo) Delete(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	delete(f.byID, id)
	return nil
}

type fakeAssignmentRepo struct {
	byOrder map[string]deliveriesDomain.Assignment
}

func newFakeAssignmentRepo(as ...deliveriesDomain.Assignment) *fakeAssignmentRepo {
	f := &fakeAssignmentRepo{byOrder: map[string]deliveriesDomain.Assignment{}}
	for _, a := range as {
		f.byOrder[a.SalesOrderID] = a
	}
	return f
}

func (f *fakeAssignmentRepo) Get(_ context.Context, id string) (*deliveriesDomain.Assignment, error) {
	a, ok := f.byOrder[id]
	if !ok {
		return nil, deliveriesDomain.ErrAssignmentNotFound
	}
	return &a, nil
}

func (f *fakeAssignmentRepo) Upsert(_ context.Context, a *deliveriesDomain.Assignment) error {
	f.byOrder[a.SalesOrderID] = *a
	return nil
}

func (f *fakeAssignmentRepo) Delete(_ context.Context, id string) error {
	if _, ok := f.byOrder[id]; !ok {
		return deliveriesDomain.ErrAssignmentNotFound
	}
	delete(f.byOrder, id)
	return nil
}

func (f *fakeAssignmentRepo) ListForCourier(_ context.Context, courierID string, from, to time.Time) ([]deliveriesDomain.Assignment, error) {
	var out []deliveriesDomain.Assignment
	for _, a := range f.byOrder {
		if a.CourierID == courierID && !a.DeliveryDate.Before(from) && !a.DeliveryDate.After(to) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeAssignmentRepo) ListForOrders(_ context.Context, ids []string) ([]deliveriesDomain.Assignment, error) {
	var out []deliveriesDomain.Assignment
	for _, id := range ids {
		if a, ok := f.byOrder[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeAssignmentRepo) CountForCourier(_ context.Context, courierID string) (int64, error) {
	var n int64
	for _, a := range f.byOrder {
		if a.CourierID == courierID {
			n++
		}
	}
	return n, nil
}

type fakePayoutRepo struct {
	paidBy   map[string]string
	created  *deliveriesDomain.Payout
	stored   map[string]*deliveriesDomain.Payout
	voided   *deliveriesDomain.Payout
	markPaid *deliveriesDomain.Payout
	listed   deliveriesDomain.PayoutPage
	list     []deliveriesDomain.Payout
	total    int64
}

func newFakePayoutRepo(paidBy map[string]string) *fakePayoutRepo {
	if paidBy == nil {
		paidBy = map[string]string{}
	}
	return &fakePayoutRepo{paidBy: paidBy, stored: map[string]*deliveriesDomain.Payout{}}
}

func (f *fakePayoutRepo) Create(_ context.Context, p *deliveriesDomain.Payout) error {
	p.ID = "p-new"
	f.created = p
	return nil
}

func (f *fakePayoutRepo) Get(_ context.Context, id string) (*deliveriesDomain.Payout, error) {
	p, ok := f.stored[id]
	if !ok {
		return nil, deliveriesDomain.ErrPayoutNotFound
	}
	return p, nil
}

func (f *fakePayoutRepo) List(_ context.Context, _ string, page deliveriesDomain.PayoutPage) ([]deliveriesDomain.Payout, int64, error) {
	f.listed = page
	return f.list, f.total, nil
}

func (f *fakePayoutRepo) MarkPaid(_ context.Context, p *deliveriesDomain.Payout) error {
	f.markPaid = p
	return nil
}

func (f *fakePayoutRepo) Void(_ context.Context, p *deliveriesDomain.Payout) error {
	f.voided = p
	return nil
}

func (f *fakePayoutRepo) PaidBy(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if p := f.paidBy[id]; p != "" {
			out[id] = p
		}
	}
	return out, nil
}

// fakeOrders is application/oms.GetSalesOrderUseCase over a fixed set.
type fakeOrders map[string]omsDomain.SalesOrder

func (f fakeOrders) Execute(_ context.Context, id string) (*appoms.GetSalesOrderResult, error) {
	o, ok := f[id]
	if !ok {
		return nil, omsDomain.ErrSalesOrderNotFound
	}
	return &appoms.GetSalesOrderResult{SalesOrder: o}, nil
}

func courierJan(active bool) *deliveriesDomain.Courier {
	return &deliveriesDomain.Courier{
		ID: "c-1", TenantID: "tenant-1", Name: "Jan", Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR",
		VATRateBasisPoints: 2100, DefaultRate: deliveriesDomain.Rate{FixedMinor: 500},
		MethodRates: map[string]deliveriesDomain.Rate{"own_van": {FixedMinor: 300, PerKmMinor: 40}}, Active: active,
	}
}

// fakeCustomers is the order -> customer read model.
type fakeCustomers map[string]string

func (f fakeCustomers) CustomerIDs(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if c, ok := f[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

type payoutsSetup struct {
	db          *gorm.DB
	couriers    *fakeCourierRepo
	assignments *fakeAssignmentRepo
	payouts     *fakePayoutRepo
	customers   fakeCustomers
	outbox      *eventrecordtest.Outbox
}

func (s payoutsSetup) uc() *deliveries.PayoutsUseCase {
	return deliveries.NewPayoutsUseCase(deliveries.PayoutsDeps{
		DB: s.db, Couriers: s.couriers, Assignments: s.assignments, Payouts: s.payouts,
		Customers: s.customers, Outbox: s.outbox, Now: clock,
	})
}

// newPayouts is the payouts use case over december() with courier Jan,
// expecting txs transactions.
func newPayouts(t *testing.T, txs int, paid map[string]string) payoutsSetup {
	return payoutsSetup{
		db: newMockGormDB(t, txs), couriers: newFakeCourierRepo(courierJan(true)), assignments: december(),
		payouts: newFakePayoutRepo(paid), customers: fakeCustomers{}, outbox: &eventrecordtest.Outbox{},
	}
}
