package parties_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 5; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type store struct {
	parties  []parties.Party
	bookings map[string][]parties.Booking
	asked    [][]string
	// readBookings are the parties whose bookings were read.
	readBookings []string
}

func (s *store) ByKeys(_ context.Context, _ parties.Kind, vats, kvks, ibans, emails []string) ([]parties.Party, error) {
	s.asked = append(s.asked, append(append(append(append([]string{}, vats...), kvks...), ibans...), emails...))
	return s.parties, nil
}
func (s *store) ByName(_ context.Context, _ parties.Kind, name string) ([]parties.Party, error) {
	s.asked = append(s.asked, []string{name})
	return s.parties, nil
}
func (s *store) All(context.Context, parties.Kind) ([]parties.Party, error) { return s.parties, nil }
func (s *store) Bookings(_ context.Context, _ parties.Kind, id string) ([]parties.Booking, error) {
	s.readBookings = append(s.readBookings, id)
	return s.bookings[id], nil
}

type customerRepo struct {
	byID   map[string]customers.Customer
	merged []string
	kept   customers.Customer
}

func (r *customerRepo) FindByID(_ context.Context, id string) (*customers.Customer, error) {
	c, ok := r.byID[id]
	if !ok {
		return nil, customers.ErrCustomerNotFound
	}
	return &c, nil
}
func (r *customerRepo) Merge(_ context.Context, keep *customers.Customer, dropID string) error {
	r.kept, r.merged = *keep, append(r.merged, dropID)
	return nil
}

type supplierRepo struct {
	byID   map[string]suppliers.Supplier
	merged []string
	kept   suppliers.Supplier
}

func (r *supplierRepo) FindByID(_ context.Context, id string) (*suppliers.Supplier, error) {
	s, ok := r.byID[id]
	if !ok {
		return nil, suppliers.ErrSupplierNotFound
	}
	return &s, nil
}
func (r *supplierRepo) Merge(_ context.Context, keep *suppliers.Supplier, dropID string) error {
	r.kept, r.merged = *keep, append(r.merged, dropID)
	return nil
}

type locks struct{ lock periods.Lock }

func (l locks) Lock(context.Context) (periods.Lock, error) { return l.lock, nil }

type fixture struct {
	svc       *appparties.Service
	store     *store
	customers *customerRepo
	suppliers *supplierRepo
	outbox    *eventrecordtest.Outbox
}

func setUp(t *testing.T, lock periods.Lock) fixture {
	f := fixture{store: &store{bookings: map[string][]parties.Booking{}}, outbox: &eventrecordtest.Outbox{},
		customers: &customerRepo{byID: map[string]customers.Customer{
			"keep": {ID: "keep", FirstName: "Jan", Email: "jan@voorbeeld.nl"},
			"drop": {ID: "drop", FirstName: "J.", Email: "jan@voorbeeld.nl", VATNumber: "NL123456782B01"},
		}},
		suppliers: &supplierRepo{byID: map[string]suppliers.Supplier{
			"keep": {ID: "keep", Name: "Groothandel"}, "drop": {ID: "drop", Name: "Groothandel BV", Email: "f@g.nl"},
		}}}
	f.svc = appparties.NewService(appparties.Deps{DB: mockDB(t), Store: f.store, Customers: f.customers, Suppliers: f.suppliers,
		Locks: locks{lock}, Outbox: f.outbox})
	return f
}

var ctx = tenant.WithTenantID(context.Background(), "11111111-1111-4111-8111-111111111111")

func june(d int) time.Time { return time.Date(2026, 6, d, 0, 0, 0, 0, time.UTC) }

func TestMergeCustomers_folds_one_into_the_other_and_posts_its_entries_again(t *testing.T) {
	f := setUp(t, periods.Lock{})
	f.store.bookings["drop"] = []parties.Booking{
		{EntryID: "e1", Auto: true, Date: june(1), SourceType: "sales_invoice", SourceID: "inv-1"},
		{EntryID: "e2", Auto: true, Date: june(2), SourceType: "invoice_payment", SourceID: "pay-1"},
	}
	require.NoError(t, f.svc.MergeCustomers(ctx, "keep", "drop"))
	assert.Equal(t, []string{"drop"}, f.customers.merged)
	assert.Equal(t, "Jan", f.customers.kept.FirstName, "keeps its own")
	assert.Equal(t, "NL123456782B01", f.customers.kept.VATNumber, "fills its empty fields")
	assert.Equal(t, []string{"customers.customer.deleted", "customers.customer.merged"}, f.outbox.Subjects())
	assert.Equal(t, "keep", f.outbox.Events[0].Data()["merged_into"])
	data := f.outbox.Events[1].Data()
	assert.Equal(t, "drop", data["merged_id"])
	assert.Equal(t, []any{"sales_invoice:inv-1", "invoice_payment:pay-1"}, data["repost"])
	for _, e := range f.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "voorbeeld", "no personal data in events")
	}
}

func TestMergeCustomers_refuses(t *testing.T) {
	yearEnd := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		keep     string
		drop     string
		bookings []parties.Booking
		want     error
	}{
		{"itself", "keep", "keep", nil, parties.ErrMergeSame},
		{"unknown", "keep", "nobody", nil, customers.ErrCustomerNotFound},
		{"a booking in a closed year", "keep", "drop", []parties.Booking{{Auto: true, Date: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)}}, parties.ErrMergeLocked},
		{"named on an entry typed in", "keep", "drop", []parties.Booking{{Date: june(1)}}, parties.ErrMergeManual},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := setUp(t, periods.Lock{YearsTo: &yearEnd})
			f.store.bookings["drop"] = c.bookings
			assert.ErrorIs(t, f.svc.MergeCustomers(ctx, c.keep, c.drop), c.want)
			assert.Empty(t, f.customers.merged)
			assert.Empty(t, f.outbox.Events)
		})
	}
}

func TestMergeSuppliers(t *testing.T) {
	f := setUp(t, periods.Lock{})
	require.NoError(t, f.svc.MergeSuppliers(ctx, "keep", "drop"))
	assert.Equal(t, []string{"drop"}, f.suppliers.merged)
	assert.Equal(t, "Groothandel", f.suppliers.kept.Name)
	assert.Equal(t, "f@g.nl", f.suppliers.kept.Email)
	assert.Equal(t, []string{"suppliers.supplier.deleted", "suppliers.supplier.merged"}, f.outbox.Subjects())
	_, listed := f.outbox.Events[1].Data()["repost"]
	assert.False(t, listed, "nothing to post again")
	assert.ErrorIs(t, f.svc.MergeSuppliers(ctx, "keep", "nobody"), suppliers.ErrSupplierNotFound)
}

// A super admin runs past row-level security, so another shop's party is
// found by id; merging it must not move that shop's references.
func TestMerge_refuses_a_party_of_another_shop(t *testing.T) {
	f := setUp(t, periods.Lock{})
	f.customers.byID["keep"] = customers.Customer{ID: "keep", TenantID: "shop-a", FirstName: "Jan"}
	f.customers.byID["drop"] = customers.Customer{ID: "drop", TenantID: "shop-b", FirstName: "J."}
	f.suppliers.byID["keep"] = suppliers.Supplier{ID: "keep", TenantID: "shop-a", Name: "Groothandel"}
	f.suppliers.byID["drop"] = suppliers.Supplier{ID: "drop", TenantID: "shop-b", Name: "Groothandel BV"}
	f.store.bookings["drop"] = []parties.Booking{{Auto: true, Date: june(1), SourceType: "sales_invoice", SourceID: "inv-b"}}

	assert.ErrorIs(t, f.svc.MergeCustomers(ctx, "keep", "drop"), customers.ErrCustomerNotFound)
	assert.ErrorIs(t, f.svc.MergeSuppliers(ctx, "keep", "drop"), suppliers.ErrSupplierNotFound)
	assert.Empty(t, f.customers.merged)
	assert.Empty(t, f.suppliers.merged)
	assert.Empty(t, f.outbox.Events)
	assert.Empty(t, f.store.readBookings, "another shop's bookings are not read")
}

func TestMerge_many_bookings_ask_for_everything_to_be_posted_again(t *testing.T) {
	f := setUp(t, periods.Lock{})
	for i := 0; i < 501; i++ {
		f.store.bookings["drop"] = append(f.store.bookings["drop"], parties.Booking{Auto: true, Date: june(1),
			SourceType: "sales_invoice", SourceID: string(rune('a'+i%26)) + time.Duration(i).String()})
	}
	require.NoError(t, f.svc.MergeCustomers(ctx, "keep", "drop"))
	data := f.outbox.Events[1].Data()
	assert.Equal(t, true, data["repost_all"])
	assert.Nil(t, data["repost"])
}

func TestDuplicates(t *testing.T) {
	f := setUp(t, periods.Lock{})
	f.store.parties = []parties.Party{
		{ID: "a", CreatedAt: june(1), Keys: parties.Keys{Name: "Jan", Email: "jan@voorbeeld.nl"}},
		{ID: "b", CreatedAt: june(2), Keys: parties.Keys{Name: "J.", Email: "jan@voorbeeld.nl"}},
	}
	got, err := f.svc.Duplicates(ctx, parties.Customer)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "a", got[0].Keep.ID)
	_, err = f.svc.Duplicates(ctx, "product")
	assert.ErrorIs(t, err, parties.ErrUnknownKind)
}

func TestFinder(t *testing.T) {
	s := &store{parties: []parties.Party{{ID: "a", Keys: parties.Keys{Email: "jan@voorbeeld.nl"}}}}
	f := appparties.Finder{Kind: parties.Customer, Store: s}
	got, err := f.FindExisting(ctx, []parties.Candidate{{Keys: parties.Keys{Name: "Jan"}}})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Empty(t, s.asked, "nothing to look up by")
	got, err = f.FindExisting(ctx, []parties.Candidate{{Keys: parties.Keys{Name: "Jan"}}, {Keys: parties.Keys{Email: "Jan@Voorbeeld.nl"}}})
	require.NoError(t, err)
	assert.Equal(t, []dedupe.Match{{Index: 1, ID: "a"}}, got)
	assert.Equal(t, [][]string{{"jan@voorbeeld.nl"}}, s.asked, "one lookup for the batch")
}

// SameName looks the read name up and suggests what parties.SameName
// does; nothing for a name too short to look up.
func TestFinder_SameName(t *testing.T) {
	s := &store{parties: []parties.Party{
		{ID: "bare", Keys: parties.Keys{Name: "Harbour Paper"}},
		{ID: "other", Keys: parties.Keys{Name: "Harbour Paper", Email: "sales@other.example.com"}},
	}}
	f := appparties.Finder{Kind: parties.Supplier, Store: s}
	got, err := f.SameName(ctx, parties.Candidate{Keys: parties.Keys{Name: "Harbour Paper B.V.", Email: "billing@paper.example.com"}})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "bare", got[0].ID)
	assert.Equal(t, [][]string{{"Harbour Paper B.V."}}, s.asked)

	got, err = f.SameName(ctx, parties.Candidate{Keys: parties.Keys{Name: "AB"}})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Len(t, s.asked, 1, "nothing to look up")
}
