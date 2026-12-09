package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// At 23:30 UTC a shop in Amsterdam is already on the next day; the
// invoice's dates follow the shop's calendar, not UTC's.

func amsterdamShop() stubShop {
	shop := dutchShop()
	shop.s.Timezone = "Europe/Amsterdam"
	return shop
}

func lateOn(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 30, 0, 0, time.UTC)
}

func amsterdamService(t *testing.T, d deps, now time.Time) *appinvoices.Service {
	return appinvoices.NewService(newMockGormDB(t), d.repo, d.customers, d.orders, dutchCodes(), amsterdamShop(), d.outbox).
		WithClock(func() time.Time { return now })
}

func TestIssue_DatesTheInvoiceOnTheShopsDay(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)

	got, err := amsterdamService(t, d, lateOn(today)).Issue(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, today.AddDate(0, 0, 1).Format("2006-01-02"), got.IssueDate.Format("2006-01-02"))
}

func TestList_OverdueByTheShopsDay(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	due := *inv.DueDate

	utc, _, err := d.service(t).WithClock(func() time.Time { return lateOn(due) }).List(shopCtx(), invoices.Filter{}, invoices.StateOverdue)
	require.NoError(t, err)
	assert.Empty(t, utc, "still the due date in UTC")

	shop, _, err := amsterdamService(t, d, lateOn(due)).List(shopCtx(), invoices.Filter{}, invoices.StateOverdue)
	require.NoError(t, err)
	require.Len(t, shop, 1, "the day after the due date in Amsterdam")
}

func amsterdamRecurring(t *testing.T, d deps, rec *memRecurring, now time.Time) *appinvoices.Service {
	return appinvoices.NewService(manyTx(t), d.repo, d.customers, d.orders, dutchCodes(), amsterdamShop(), d.outbox).
		WithClock(func() time.Time { return now }).WithRecurring(rec)
}

func TestRecurring_FollowsTheShopsDay(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	in := monthly() // starts the day after today

	_, err := amsterdamRecurring(t, d, rec, lateOn(today)).CreateRecurring(shopCtx(), in)
	assert.ErrorIs(t, err, invoices.ErrRecurringStartsToday, "that is already today in Amsterdam")

	r, err := amsterdamRecurring(t, d, rec, today).CreateRecurring(shopCtx(), in)
	require.NoError(t, err)

	due, err := amsterdamRecurring(t, d, rec, lateOn(today)).DueRecurring(shopCtx())
	require.NoError(t, err)
	require.Len(t, due, 1, "a candidate for a shop already on its start date")

	made, _, err := amsterdamRecurring(t, d, rec, lateOn(today)).MakeRecurring(shopCtx(), r.ID)
	require.NoError(t, err)
	require.Len(t, made, 1)
	assert.Equal(t, today.AddDate(0, 0, 1).Format("2006-01-02"), made[0].IssueDate.Format("2006-01-02"))
}

func TestMakeRecurring_NotYetDueForTheShopMakesNothing(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	r, err := recurringService(t, d, rec, today).CreateRecurring(shopCtx(), monthly())
	require.NoError(t, err)

	// A UTC shop at 23:30 is still on today; DueRecurring may list the
	// schedule a day early, MakeRecurring must not make it yet.
	made, _, err := recurringService(t, d, rec, lateOn(today)).MakeRecurring(shopCtx(), r.ID)
	require.NoError(t, err)
	assert.Empty(t, made)
}
