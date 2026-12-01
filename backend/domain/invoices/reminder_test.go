package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// overdue is an issued invoice due on day, unpaid.
func overdue() invoices.Invoice {
	inv := issued()
	due := day
	inv.DueDate = &due
	return inv
}

func sentOn(days ...int) []invoices.Reminder {
	out := make([]invoices.Reminder, len(days))
	for i, d := range days {
		out[i] = invoices.Reminder{Number: i + 1, SentAt: day.AddDate(0, 0, d).Add(9 * time.Hour)}
	}
	return out
}

func TestReminderDue(t *testing.T) {
	plan := invoices.ReminderSchedule{FirstAfterDays: 7, RepeatDays: 14, Max: 3}
	paid := overdue()
	paid.Payments = []invoices.Payment{{AmountMinor: paid.Totals().Gross}}
	part := overdue()
	part.Payments = []invoices.Payment{{AmountMinor: 100}}
	external := overdue()
	external.External = true
	draftInv := draft(line("a", 1000, 100, 0))
	credit := overdue()
	c := "inv-0"
	credit.CreditsInvoiceID = &c

	cases := []struct {
		name  string
		inv   invoices.Invoice
		today int
		sent  []invoices.Reminder
		to    string
		want  bool
	}{
		{"not yet: 6 days late", overdue(), 6, nil, "a@example.com", false},
		{"first: 7 days late", overdue(), 7, nil, "a@example.com", true},
		{"first, later still", overdue(), 30, nil, "a@example.com", true},
		{"partly paid still owes", part, 7, nil, "a@example.com", true},
		{"second too soon", overdue(), 20, sentOn(7), "a@example.com", false},
		{"second after the repeat", overdue(), 21, sentOn(7), "a@example.com", true},
		{"after a manual one, waits from it", overdue(), 10, sentOn(5), "a@example.com", false},
		{"not twice the same day", overdue(), 7, sentOn(7), "a@example.com", false},
		{"all sent", overdue(), 100, sentOn(7, 21, 35), "a@example.com", false},
		{"nobody to email", overdue(), 7, nil, " ", false},
		{"paid", paid, 7, nil, "a@example.com", false},
		{"external", external, 7, nil, "a@example.com", false},
		{"draft", draftInv, 7, nil, "a@example.com", false},
		{"credit note", credit, 7, nil, "a@example.com", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.inv.ReminderDue(day.AddDate(0, 0, tc.today), plan, tc.sent, tc.to))
		})
	}
}

func TestCanRemind(t *testing.T) {
	assert.NoError(t, overdue().CanRemind(day.AddDate(0, 0, 1)))
	assert.ErrorIs(t, overdue().CanRemind(day), invoices.ErrNotOverdue, "due today is not late yet")
	external := overdue()
	external.External = true
	assert.ErrorIs(t, external.CanRemind(day.AddDate(0, 0, 1)), invoices.ErrExternalNotHere)
	assert.ErrorIs(t, draft(line("a", 1000, 100, 0)).CanRemind(day), invoices.ErrNotOverdue)
}

func TestDaysOverdue(t *testing.T) {
	assert.Equal(t, 0, overdue().DaysOverdue(day))
	assert.Equal(t, 9, overdue().DaysOverdue(day.AddDate(0, 0, 9).Add(23*time.Hour)))
	assert.Equal(t, 0, draft(line("a", 1000, 100, 0)).DaysOverdue(day.AddDate(0, 0, 9)))
}

func TestNextReminder(t *testing.T) {
	assert.Equal(t, 1, invoices.NextReminder(nil))
	assert.Equal(t, 3, invoices.NextReminder(sentOn(1, 2)))
}
