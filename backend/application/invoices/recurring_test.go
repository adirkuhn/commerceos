package invoices_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

type memRecurring struct{ byID map[string]invoices.Recurring }

func (m *memRecurring) Create(_ context.Context, r *invoices.Recurring) error {
	r.ID = fmt.Sprintf("rec-%d", len(m.byID)+1)
	m.byID[r.ID] = *r
	return nil
}
func (m *memRecurring) Get(_ context.Context, id string) (*invoices.Recurring, error) {
	r, ok := m.byID[id]
	if !ok {
		return nil, invoices.ErrRecurringNotFound
	}
	return &r, nil
}
func (m *memRecurring) List(context.Context) ([]invoices.Recurring, error) {
	var out []invoices.Recurring
	for _, r := range m.byID {
		out = append(out, r)
	}
	return out, nil
}
func (m *memRecurring) Update(_ context.Context, r *invoices.Recurring) error {
	m.byID[r.ID] = *r
	return nil
}
func (m *memRecurring) Delete(_ context.Context, id string) error {
	if _, ok := m.byID[id]; !ok {
		return invoices.ErrRecurringNotFound
	}
	delete(m.byID, id)
	return nil
}
func (m *memRecurring) ListDue(_ context.Context, day time.Time) ([]invoices.Recurring, error) {
	var out []invoices.Recurring
	for _, r := range m.byID {
		if r.Due(day) {
			out = append(out, r)
		}
	}
	return out, nil
}

// manyTx answers any number of tenant transactions.
func manyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 20; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func recurringService(t *testing.T, d deps, rec *memRecurring, now time.Time) *appinvoices.Service {
	return appinvoices.NewService(manyTx(t), d.repo, d.customers, d.orders, dutchCodes(), dutchShop(), d.outbox).
		WithClock(func() time.Time { return now }).WithRecurring(rec)
}

func monthly() invoices.RecurringInput {
	return invoices.RecurringInput{CustomerID: "cust-1", Every: 1, Unit: invoices.Month, StartDate: today.AddDate(0, 0, 1),
		Lines: []invoices.RecurringLine{{Description: "Hosting", QuantityMilli: 1000, UnitPriceMinor: 2500, VATCodeID: str("sales_high")}}}
}

func TestCreateRecurring(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	in := monthly()
	in.AutoSend = true

	r, err := recurringService(t, d, rec, today).CreateRecurring(shopCtx(), in)

	require.NoError(t, err)
	assert.Equal(t, "EUR", r.Currency, "the shop's currency")
	assert.True(t, r.AutoSend, "the customer has an email address")
	e := lastEvent(t, d)
	assert.Equal(t, "invoices.recurring_invoice.created", e.Subject)

	in.CustomerID = "nobody"
	_, err = recurringService(t, d, rec, today).CreateRecurring(shopCtx(), in)
	assert.Error(t, err)
}

func TestMakeRecurring_issuesEachMissedDateOnce(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	r, err := recurringService(t, d, rec, today).CreateRecurring(shopCtx(), monthly())
	require.NoError(t, err)
	twoMonthsOn := today.AddDate(0, 2, 2)

	made, after, err := recurringService(t, d, rec, twoMonthsOn).MakeRecurring(shopCtx(), r.ID)

	require.NoError(t, err)
	require.Len(t, made, 3, "27 Nov, 27 Dec and 27 Jan")
	for i, inv := range made {
		assert.Equal(t, invoices.Issued, inv.Status, "never a draft")
		assert.Equal(t, today.AddDate(0, i, 1).Format("2006-01-02"), inv.IssueDate.Format("2006-01-02"))
		assert.Equal(t, r.ID, *inv.RecurringID)
		assert.Equal(t, "Example Shop B.V.", inv.BillTo.Name)
		assert.Equal(t, int64(3025), inv.Totals().Gross)
	}
	assert.NotEqual(t, made[0].Number, made[1].Number)
	assert.Equal(t, "2027-02-27", after.NextDate.Format("2006-01-02"))

	again, _, err := recurringService(t, d, rec, twoMonthsOn).MakeRecurring(shopCtx(), r.ID)
	require.NoError(t, err)
	assert.Empty(t, again, "made once")
}

func TestRecurring_pausedMakesNoneAndResumingSkipsWhatWasMissed(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	r, err := recurringService(t, d, rec, today).CreateRecurring(shopCtx(), monthly())
	require.NoError(t, err)
	_, err = recurringService(t, d, rec, today).SetRecurringActive(shopCtx(), r.ID, false)
	require.NoError(t, err)
	later := today.AddDate(0, 3, 0)

	made, _, err := recurringService(t, d, rec, later).MakeRecurring(shopCtx(), r.ID)
	require.NoError(t, err)
	assert.Empty(t, made)

	resumed, err := recurringService(t, d, rec, later).SetRecurringActive(shopCtx(), r.ID, true)
	require.NoError(t, err)
	assert.False(t, resumed.NextDate.Before(time.Date(later.Year(), later.Month(), later.Day(), 0, 0, 0, 0, time.UTC)))
}

func TestDueRecurring(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	_, err := recurringService(t, d, rec, today).CreateRecurring(shopCtx(), monthly())
	require.NoError(t, err)

	due, err := recurringService(t, d, rec, today.AddDate(0, 0, -1)).DueRecurring(context.Background())
	require.NoError(t, err)
	assert.Empty(t, due, "it starts two days on")

	due, err = recurringService(t, d, rec, today).DueRecurring(context.Background())
	require.NoError(t, err)
	assert.Len(t, due, 1, "listed a day early, for shops whose day is ahead of UTC's; MakeRecurring decides")

	due, err = recurringService(t, d, rec, today.AddDate(0, 0, 1)).DueRecurring(context.Background())
	require.NoError(t, err)
	assert.Len(t, due, 1)
}
