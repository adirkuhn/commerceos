package invoices_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// memReminders keeps reminders in memory.
type memReminders struct {
	byInvoice  map[string][]invoices.Reminder
	candidates []invoices.ReminderCandidate
	askedOn    time.Time
}

func newMemReminders() *memReminders {
	return &memReminders{byInvoice: map[string][]invoices.Reminder{}}
}

func (m *memReminders) List(_ context.Context, id string) ([]invoices.Reminder, error) {
	return m.byInvoice[id], nil
}

func (m *memReminders) Create(_ context.Context, r *invoices.Reminder) error {
	r.ID = fmt.Sprintf("rem-%d", len(m.byInvoice[r.InvoiceID])+1)
	m.byInvoice[r.InvoiceID] = append(m.byInvoice[r.InvoiceID], *r)
	return nil
}

func (m *memReminders) Candidates(_ context.Context, today time.Time) ([]invoices.ReminderCandidate, error) {
	m.askedOn = today
	return m.candidates, nil
}

func issuedFor(t *testing.T, d deps) *invoices.Invoice {
	svc := d.service(t)
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	inv, err = d.service(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	return inv
}

func TestRecordReminder_StoredAndAnnounced(t *testing.T) {
	d, rems := newDeps(), newMemReminders()
	inv := issuedFor(t, d)
	d.outbox.Events = nil

	r := &invoices.Reminder{InvoiceID: inv.ID, Number: 1, SentAt: today, Manual: true}
	require.NoError(t, d.service(t).WithReminders(rems).RecordReminder(shopCtx(), r))

	assert.Equal(t, "rem-1", r.ID)
	assert.Equal(t, tenantID, r.TenantID)
	list, err := d.service(t).WithReminders(rems).Reminders(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.reminder.sent", e.Subject)
	assert.Equal(t, map[string]any{"invoice_number": inv.Number, "reminder": float64(1), "manual": true}, e.Data(), "no recipient or names")
}

func TestReminders_OfAnUnknownInvoice(t *testing.T) {
	_, err := newDeps().service(t).WithReminders(newMemReminders()).Reminders(shopCtx(), "nope")
	assert.ErrorIs(t, err, invoices.ErrNotFound)
}

func TestReminderCandidates_OfEveryShopToday(t *testing.T) {
	rems := newMemReminders()
	rems.candidates = []invoices.ReminderCandidate{{TenantID: tenantID, InvoiceID: "inv-1"}}

	got, err := newDeps().service(t).WithReminders(rems).ReminderCandidates(context.Background())

	require.NoError(t, err)
	assert.Equal(t, rems.candidates, got)
	assert.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), rems.askedOn,
		"a day past the UTC date, so shops already on tomorrow are listed; each is then checked on its own day")
}
