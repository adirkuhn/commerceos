package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// issuedForReopen is an invoice issued here today as 2026-0007, never
// sent or paid.
func issuedForReopen(t *testing.T) invoices.Invoice {
	t.Helper()
	inv := draft(line("Repair", 1000, 10000, 2100))
	require.NoError(t, inv.Issue("2026-0007", day))
	require.NoError(t, inv.FixPaymentText("Please pay within 14 days."))
	return inv
}

func TestCheckReopen_AllowsAnUnsentUnpaidInvoiceInAnOpenPeriod(t *testing.T) {
	inv := issuedForReopen(t)
	before := day.AddDate(0, 0, -1)
	assert.NoError(t, invoices.CheckReopen(inv, invoices.ReopenFacts{}, periods.Lock{VATTo: &before, YearsTo: &before}))
}

func TestCheckReopen_EachRefusalHasItsOwnCode(t *testing.T) {
	onDay := day
	cases := []struct {
		name  string
		edit  func(*invoices.Invoice)
		facts invoices.ReopenFacts
		lock  periods.Lock
		want  error
	}{
		{name: "a draft", edit: func(i *invoices.Invoice) { *i = draft(line("x", 1000, 100, 0)) }, want: invoices.ErrNotIssued},
		{name: "external", edit: func(i *invoices.Invoice) { i.External = true }, want: invoices.ErrReopenExternal},
		{name: "from an order", edit: func(i *invoices.Invoice) { i.SalesOrderID = ptr("order") }, want: invoices.ErrReopenOrder},
		{name: "sent", edit: func(i *invoices.Invoice) { at := day; i.SentAt = &at }, want: invoices.ErrReopenSent},
		{name: "a send planned, failed or cancelled", facts: invoices.ReopenFacts{Sends: 1}, want: invoices.ErrReopenSent},
		{name: "a reminder went out", edit: func(i *invoices.Invoice) { i.RemindersSent = 1 }, want: invoices.ErrReopenSent},
		{name: "paid", edit: func(i *invoices.Invoice) {
			i.Payments = []invoices.Payment{{ID: "p", PaidOn: day, AmountMinor: 100}}
		}, want: invoices.ErrReopenPaid},
		{name: "credited", edit: func(i *invoices.Invoice) {
			i.CreditNotes = []invoices.CreditNoteRef{{ID: "c", Number: "2026-0008"}}
		}, want: invoices.ErrReopenCredited},
		{name: "a draft credit note for it", facts: invoices.ReopenFacts{CreditNotes: 1}, want: invoices.ErrReopenCredited},
		{name: "in a filed VAT period", lock: periods.Lock{VATTo: &onDay}, want: invoices.ErrReopenPeriodLocked},
		{name: "in a closed year", lock: periods.Lock{YearsTo: &onDay}, want: invoices.ErrReopenPeriodLocked},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inv := issuedForReopen(t)
			if c.edit != nil {
				c.edit(&inv)
			}
			assert.ErrorIs(t, invoices.CheckReopen(inv, c.facts, c.lock), c.want)
		})
	}
}

func TestCheckReopen_RefusalsSayWhatToDoInstead(t *testing.T) {
	for _, err := range []error{invoices.ErrReopenExternal, invoices.ErrReopenSent, invoices.ErrReopenCredited, invoices.ErrReopenPeriodLocked} {
		assert.Contains(t, err.Error(), "credit note")
	}
	assert.Contains(t, invoices.ErrReopenPaid.Error(), "remove its payments")
	assert.Contains(t, invoices.ErrReopenOrder.Error(), "order")
}

func TestCheckReopen_BeforeTheBooksStartIsNoLock(t *testing.T) {
	inv := issuedForReopen(t)
	from := day.AddDate(0, 1, 0)
	assert.NoError(t, invoices.CheckReopen(inv, invoices.ReopenFacts{}, periods.Lock{BooksFrom: &from}),
		"nothing of it is booked, and no return counted it")
}

func TestReopen_BackToDraftKeepingItsNumber(t *testing.T) {
	inv := issuedForReopen(t)
	issued := *inv.IssueDate
	later := day.Add(time.Hour)

	inv.Reopen(later)

	assert.Equal(t, invoices.Draft, inv.Status)
	assert.Equal(t, "2026-0007", inv.Number, "the number stays reserved")
	assert.True(t, inv.NumberKept())
	assert.Equal(t, issued, *inv.IssueDate, "the issue date stays as chosen")
	assert.Nil(t, inv.DueDate, "worked out again on issue")
	assert.Empty(t, inv.PaymentText, "issuing picks the paid or unpaid text again")
	assert.Equal(t, later, inv.UpdatedAt)
}

func TestReopen_ReissueKeepsTheNumber(t *testing.T) {
	inv := issuedForReopen(t)
	inv.Reopen(day)
	inv.PaymentTermDays = 30

	require.NoError(t, inv.Issue("2026-0009", day.AddDate(0, 0, 3)))

	assert.Equal(t, "2026-0007", inv.Number, "the kept number, not the one offered")
	assert.Equal(t, day, *inv.IssueDate, "its issue date, not today")
	assert.Equal(t, day.AddDate(0, 0, 30), *inv.DueDate, "due date worked out again")
	assert.False(t, inv.NumberKept(), "issued again")
}

func TestNumberKept_OnlyAReopenedDraft(t *testing.T) {
	assert.False(t, draft().NumberKept(), "a new draft has no number yet")
	assert.False(t, issuedForReopen(t).NumberKept(), "an issued invoice is numbered, not reserving")
}

func TestKeepNumbered(t *testing.T) {
	prev := issuedForReopen(t)
	prev.Reopen(day)
	other := day.AddDate(0, 0, 1)
	same := day.Add(5 * time.Hour)

	next := prev
	next.IssueDate = nil
	require.NoError(t, invoices.KeepNumbered(prev, &next))
	assert.Equal(t, day, *next.IssueDate, "none typed keeps it")

	next.IssueDate = &same
	assert.NoError(t, invoices.KeepNumbered(prev, &next), "the same day")

	next.IssueDate = &other
	assert.ErrorIs(t, invoices.KeepNumbered(prev, &next), invoices.ErrNumberKeptDate)

	fresh := draft()
	assert.NoError(t, invoices.KeepNumbered(fresh, &next), "a new draft dates freely")
}

func TestKeepNumbered_KeepsItsWorkflow(t *testing.T) {
	prev := issuedForReopen(t)
	prev.WorkflowID = ptr("wf-standard")
	prev.Reopen(day)

	next := prev
	next.WorkflowID = ptr("wf-trade")
	assert.ErrorIs(t, invoices.KeepNumbered(prev, &next), invoices.ErrNumberKeptWorkflow, "its number is of its workflow's series")

	next.WorkflowID = ptr("wf-standard")
	assert.NoError(t, invoices.KeepNumbered(prev, &next))

	fresh := draft()
	assert.NoError(t, invoices.KeepNumbered(fresh, &next), "a new draft picks any workflow")
}
