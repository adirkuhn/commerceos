package paydedupe_test

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "tenant-1") }

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectRollback()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type store struct {
	refs     map[string][]dedupe.Ref
	suspects []string
	removed  [2]string
	booked   []time.Time
}

func (s *store) Lookup(_ context.Context, entity, source, conn string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for id, rs := range s.refs {
		for _, r := range rs {
			for _, x := range ids {
				if r.Entity == entity && r.Source == source && r.ConnectionID == conn && r.ExternalID == x {
					out[x] = id
				}
			}
		}
	}
	return out, nil
}

func (s *store) Add(_ context.Context, refs []dedupe.Ref) error {
	for _, r := range refs {
		s.refs[r.EntityID] = append(s.refs[r.EntityID], r)
	}
	return nil
}

func (s *store) RefsOf(_ context.Context, _ string, ids []string) (map[string][]dedupe.Ref, error) {
	out := map[string][]dedupe.Ref{}
	for _, id := range ids {
		out[id] = s.refs[id]
	}
	return out, nil
}

func (s *store) Suspects(_ context.Context, kind paydedupe.Kind, _ int) ([]string, error) {
	if kind == paydedupe.OnIncoming {
		return s.suspects, nil
	}
	return nil, nil
}

func (s *store) Remove(_ context.Context, _ paydedupe.Kind, keep, drop string) error {
	s.removed = [2]string{keep, drop}
	return nil
}

func (s *store) BookedOn(context.Context, []string) ([]time.Time, error) { return s.booked, nil }

type docs map[string]incoming.Document

func (d docs) Get(_ context.Context, id string) (*incoming.Document, error) {
	doc, ok := d[id]
	if !ok {
		return nil, incoming.ErrNotFound
	}
	return &doc, nil
}

type noInvoices struct{}

func (noInvoices) Get(context.Context, string) (*invoices.Invoice, error) {
	return nil, invoices.ErrNotFound
}

type locks periods.Lock

func (l locks) Lock(context.Context) (periods.Lock, error) { return periods.Lock(l), nil }

var day = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

// bill is a booked purchase invoice of 100.00 paid twice: once on the
// bank, once by the bookkeeping import a day before.
func bill() incoming.Document {
	tx := "tx-1"
	return incoming.Document{ID: "doc-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, Currency: "EUR", Reference: "F-1",
		PricesIncludeTax: true, Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 10000}},
		Payments: []incoming.Payment{
			{ID: "bank", DocumentID: "doc-1", PaidOn: day, AmountMinor: 10000, BankTransactionID: &tx, BankLink: "auto"},
			{ID: "imported", DocumentID: "doc-1", PaidOn: day.AddDate(0, 0, -1), AmountMinor: 10000},
		}}
}

func service(t *testing.T, s *store, d docs, lock periods.Lock) (*apppaydedupe.Service, *eventrecordtest.Outbox) {
	out := &eventrecordtest.Outbox{}
	return apppaydedupe.NewService(apppaydedupe.Deps{DB: mockDB(t), Store: s, Invoices: noInvoices{}, Incoming: d, Locks: locks(lock), Outbox: out,
		Now: func() time.Time { return day }}), out
}

func TestSuspected_listsThePaymentRecordedTwice(t *testing.T) {
	s := &store{refs: map[string][]dedupe.Ref{"imported": {{Source: paydedupe.SourceBookkeepingImport, ExternalID: "9"}}}, suspects: []string{"doc-1"}}
	svc, _ := service(t, s, docs{"doc-1": bill()}, periods.Lock{})

	got, err := svc.Suspected(ctx())

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "bank", got[0].Keep.ID)
	assert.Equal(t, "imported", got[0].Drop.ID)
	assert.Equal(t, paydedupe.SourceBookkeepingImport, got[0].Drop.Source())
	assert.Equal(t, int64(10000), got[0].Document.Owed)
	assert.Equal(t, int64(20000), got[0].Document.Paid)
}

func TestMerge_removesTheSecondAndReversesItsEntry(t *testing.T) {
	s := &store{refs: map[string][]dedupe.Ref{}}
	svc, out := service(t, s, docs{"doc-1": bill()}, periods.Lock{})

	require.NoError(t, svc.Merge(ctx(), paydedupe.OnIncoming, "doc-1", "bank", "imported"))

	assert.Equal(t, [2]string{"bank", "imported"}, s.removed)
	assert.Equal(t, []string{"incoming.payment.deleted", "incoming.payment.merged"}, out.Subjects())
}

func TestMerge_refusals(t *testing.T) {
	s := &store{refs: map[string][]dedupe.Ref{}}
	svc, _ := service(t, s, docs{"doc-1": bill()}, periods.Lock{})
	assert.ErrorIs(t, svc.Merge(ctx(), paydedupe.OnIncoming, "doc-1", "imported", "bank"), paydedupe.ErrMergeKeepBank)
	svc, _ = service(t, s, docs{"doc-1": bill()}, periods.Lock{})
	assert.ErrorIs(t, svc.Merge(ctx(), paydedupe.OnIncoming, "doc-1", "bank", "nope"), apppaydedupe.ErrPaymentNotFound)

	paid := bill()
	paid.Payments = paid.Payments[:1]
	paid.Payments = append(paid.Payments, incoming.Payment{ID: "other", DocumentID: "doc-1", PaidOn: day, AmountMinor: 10000})
	paid.Lines[0].UnitPriceMinor = 20000
	svc, _ = service(t, s, docs{"doc-1": paid}, periods.Lock{})
	assert.ErrorIs(t, svc.Merge(ctx(), paydedupe.OnIncoming, "doc-1", "bank", "other"), paydedupe.ErrMergeNotOverpaid, "two part payments")

	s.booked = []time.Time{day.AddDate(0, 0, -1)}
	svc, _ = service(t, s, docs{"doc-1": bill()}, periods.Lock{YearsTo: &day})
	assert.ErrorIs(t, svc.Merge(ctx(), paydedupe.OnIncoming, "doc-1", "bank", "imported"), paydedupe.ErrMergeLocked)
}

func TestRecorded_linksTheSamePaymentFromAnotherSource(t *testing.T) {
	s := &store{refs: map[string][]dedupe.Ref{}}
	stored := []paydedupe.Payment{{ID: "typed", PaidOn: day, AmountMinor: 5000}}
	src := dedupe.Ref{Source: paydedupe.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "77"}

	id, found, linked, err := apppaydedupe.Recorded(ctx(), s, paydedupe.OnInvoice, stored, src, paydedupe.Candidate{PaidOn: day.AddDate(0, 0, 1), AmountMinor: 5000})
	require.NoError(t, err)
	assert.True(t, found)
	assert.True(t, linked)
	assert.Equal(t, "typed", id)
	assert.Equal(t, paydedupe.InvoiceEntity, s.refs["typed"][0].Entity)

	// The import's next run finds it by its id, and links nothing new.
	id, found, linked, err = apppaydedupe.Recorded(ctx(), s, paydedupe.OnInvoice, nil, src, paydedupe.Candidate{PaidOn: day, AmountMinor: 5000})
	require.NoError(t, err)
	assert.True(t, found)
	assert.False(t, linked)
	assert.Equal(t, "typed", id)

	// A second payment of the import, equal to the first: recorded.
	_, found, _, err = apppaydedupe.Recorded(ctx(), s, paydedupe.OnInvoice, []paydedupe.Payment{{ID: "typed", PaidOn: day, AmountMinor: 5000}},
		dedupe.Ref{Source: paydedupe.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "78"}, paydedupe.Candidate{PaidOn: day, AmountMinor: 5000})
	require.NoError(t, err)
	assert.False(t, found)
}
