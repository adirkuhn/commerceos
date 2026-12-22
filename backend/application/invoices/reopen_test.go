package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// fakeReopenFacts is what the store says about each invoice's sends and
// credit notes.
type fakeReopenFacts map[string]invoices.ReopenFacts

func (f fakeReopenFacts) ReopenFacts(_ context.Context, id string) (invoices.ReopenFacts, error) {
	return f[id], nil
}

// reopenable is a service that reopens, and an invoice issued with it
// (2026-0001, asking to be paid) that may be.
func reopenable(t *testing.T, d deps, facts fakeReopenFacts, lock periods.Lock) (func(*testing.T) *appinvoices.Service, invoices.Invoice) {
	t.Helper()
	texts := &fixedTexts{}
	svc := func(t *testing.T) *appinvoices.Service {
		return d.service(t).WithPaymentTexts(texts).WithReopen(appinvoices.Reopen{Facts: facts, Locks: fakeLocks(lock)})
	}
	inv := draftFor(t, d)
	issued, err := svc(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	require.Equal(t, "Pay 2026-0001", issued.PaymentText)
	return svc, *issued
}

func TestReopen_BackToADraftThatKeepsItsNumber(t *testing.T) {
	d := newDeps()
	svc, inv := reopenable(t, d, fakeReopenFacts{}, periods.Lock{})

	got, err := svc(t).Reopen(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, got.Status)
	assert.Equal(t, "2026-0001", got.Number)
	assert.Empty(t, got.PaymentText)
	assert.Nil(t, got.DueDate)
	assert.Equal(t, 1, d.repo.counter[standard(2026)], "the counter is untouched")
	saved := d.repo.byID[inv.ID]
	assert.Equal(t, invoices.Draft, saved.Status, "saved")

	e := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, "invoices.invoice.reopened", e.Subject)
	assert.Equal(t, map[string]any{"number": "2026-0001"}, e.Data())
	assert.Equal(t, [2]any{"issued", "draft"}, e.Changes()["status"])
	assert.Equal(t, [2]any{"Pay 2026-0001", ""}, e.Changes()["payment_text"])
	assert.Equal(t, [2]any{"2026-12-26T00:00:00Z", nil}, e.Changes()["due_date"])
}

func TestReopen_ReissueReusesTheNumberAndWorksTheDueDateOutAgain(t *testing.T) {
	d := newDeps()
	svc, inv := reopenable(t, d, fakeReopenFacts{}, periods.Lock{})
	_, err := svc(t).Reopen(shopCtx(), inv.ID)
	require.NoError(t, err)
	_, err = svc(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{CustomerID: str("cust-1"), PaymentTermDays: days(7),
		IssueDate: inv.IssueDate, Lines: []appinvoices.LineInput{coffee(), coffee()}})
	require.NoError(t, err)

	got, err := svc(t).Issue(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, "2026-0001", got.Number, "the kept number")
	assert.Equal(t, 1, d.repo.counter[standard(2026)], "no number taken")
	assert.Equal(t, *inv.IssueDate, *got.IssueDate, "the issue date as chosen")
	assert.Equal(t, inv.IssueDate.AddDate(0, 0, 7), *got.DueDate)
	assert.Equal(t, "Pay 2026-0001", got.PaymentText, "the payment text picked again")
	assert.Equal(t, int64(5450), got.Totals().Gross)
	assert.Equal(t, []string{"invoices.invoice.created", "invoices.invoice.issued", "invoices.invoice.reopened",
		"invoices.invoice.updated", "invoices.invoice.issued"}, d.outbox.Subjects())
}

func TestReopen_Refusals(t *testing.T) {
	d := newDeps()
	locked := today
	svc, inv := reopenable(t, d, fakeReopenFacts{}, periods.Lock{VATTo: &locked})

	_, err := svc(t).Reopen(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrReopenPeriodLocked)
	assert.ErrorIs(t, svc(t).CheckReopen(shopCtx(), inv.ID), invoices.ErrReopenPeriodLocked, "the check says the same")

	d2 := newDeps()
	svc2, inv2 := reopenable(t, d2, fakeReopenFacts{}, periods.Lock{})
	svc2 = func(t *testing.T) *appinvoices.Service {
		return d2.service(t).WithReopen(appinvoices.Reopen{Facts: fakeReopenFacts{inv2.ID: {Sends: 1}}, Locks: fakeLocks{}})
	}
	_, err = svc2(t).Reopen(shopCtx(), inv2.ID)
	assert.ErrorIs(t, err, invoices.ErrReopenSent)
	assert.Equal(t, invoices.Issued, d2.repo.byID[inv2.ID].Status, "left as it was")
	assert.Equal(t, "invoices.invoice.issued", d2.outbox.Events[len(d2.outbox.Events)-1].Subject, "nothing recorded")
}

func TestReopen_OffWithoutItsDependencies(t *testing.T) {
	d := newDeps()
	inv := draftFor(t, d)
	_, err := d.service(t).Reopen(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, appinvoices.ErrReopenOff)
}

func TestReopened_DraftKeepsItsIssueDateAndIsNeverDeleted(t *testing.T) {
	d := newDeps()
	svc, inv := reopenable(t, d, fakeReopenFacts{}, periods.Lock{})
	_, err := svc(t).Reopen(shopCtx(), inv.ID)
	require.NoError(t, err)

	other := inv.IssueDate.AddDate(0, 0, 3)
	_, err = svc(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{CustomerID: str("cust-1"), IssueDate: &other,
		Lines: []appinvoices.LineInput{coffee()}})
	assert.ErrorIs(t, err, invoices.ErrNumberKeptDate, "its number was given on that date")

	assert.ErrorIs(t, svc(t).DeleteDraft(shopCtx(), inv.ID), invoices.ErrNumberKept, "no gap in the series")
	assert.Contains(t, d.repo.byID, inv.ID)
}
