package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// senderPicks is a stub senders.Checker: known ids, true when archived.
type senderPicks map[string]bool

func (p senderPicks) Usable(_ context.Context, id *string) error {
	if id == nil {
		return nil
	}
	archived, ok := p[*id]
	switch {
	case !ok:
		return senders.ErrNotFound
	case archived:
		return senders.ErrArchived
	}
	return nil
}

// sendingWorkflows: the default workflow sends as "s-default", Trade as
// the company.
var sendingWorkflows = stubWorkflows{
	{ID: "wf-standard", Name: "Standard", PaymentTermDays: 21, NumberFormat: workflows.StandardNumberFormat, IsDefault: true, SenderIdentityID: str("s-default")},
	{ID: "wf-trade", Name: "Trade", PaymentTermDays: 60, NumberFormat: "T{year}/{number:3}"},
}

func (d deps) senderService(t *testing.T) *appinvoices.Service {
	return recurringService(t, d, &memRecurring{byID: map[string]invoices.Recurring{}}, today).WithWorkflows(sendingWorkflows).
		WithSenders(senderPicks{"s-outlet": false, "s-old": true, "s-default": false})
}

func draftIn(t *testing.T, svc *appinvoices.Service, workflowID *string) *invoices.Invoice {
	t.Helper()
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), WorkflowID: workflowID, Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	return inv
}

func TestSetSenderIdentity_onADraft(t *testing.T) {
	d := newDeps()
	svc := d.senderService(t)
	inv := draftIn(t, svc, nil)

	got, err := svc.SetSenderIdentity(shopCtx(), inv.ID, str("s-outlet"))
	require.NoError(t, err)
	assert.Equal(t, str("s-outlet"), got.SenderIdentityID)
	assert.Equal(t, str("s-outlet"), d.repo.byID[inv.ID].SenderIdentityID)
	last := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, "invoices.invoice.updated", last.Subject)
	assert.Equal(t, map[string][2]any{"sender_identity_id": {nil, "s-outlet"}}, last.Changes())

	got, err = svc.SetSenderIdentity(shopCtx(), inv.ID, str(""))
	require.NoError(t, err)
	assert.Nil(t, got.SenderIdentityID, "back to its workflow's")
}

func TestSetSenderIdentity_refused(t *testing.T) {
	d := newDeps()
	svc := d.senderService(t)
	inv := draftIn(t, svc, nil)
	events := len(d.outbox.Events)

	_, err := svc.SetSenderIdentity(shopCtx(), inv.ID, str("s-old"))
	assert.ErrorIs(t, err, senders.ErrArchived)
	_, err = svc.SetSenderIdentity(shopCtx(), inv.ID, str("s-other-shop"))
	assert.ErrorIs(t, err, senders.ErrNotFound)

	issued, err := svc.Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	_, err = svc.SetSenderIdentity(shopCtx(), issued.ID, str("s-outlet"))
	assert.ErrorIs(t, err, senders.ErrFixed)
	assert.Len(t, d.outbox.Events, events+1, "only the issue")
}

func TestIssue_fixesTheWorkflowsSender(t *testing.T) {
	d := newDeps()
	svc := d.senderService(t)

	inv, err := svc.Issue(shopCtx(), draftIn(t, svc, nil).ID)
	require.NoError(t, err)
	assert.Equal(t, str("s-default"), inv.SenderIdentityID, "the default workflow's")
	assert.Equal(t, str("s-default"), d.repo.byID[inv.ID].SenderIdentityID)

	trade, err := svc.Issue(shopCtx(), draftIn(t, svc, str("wf-trade")).ID)
	require.NoError(t, err)
	assert.Nil(t, trade.SenderIdentityID, "a workflow without one sends as the company")

	own := draftIn(t, svc, nil)
	_, err = svc.SetSenderIdentity(shopCtx(), own.ID, str("s-outlet"))
	require.NoError(t, err)
	mine, err := svc.Issue(shopCtx(), own.ID)
	require.NoError(t, err)
	assert.Equal(t, str("s-outlet"), mine.SenderIdentityID, "its own pick")
}

func TestCreditNote_goesOutAsItsInvoice(t *testing.T) {
	d := newDeps()
	svc := d.senderService(t)
	inv, err := svc.Issue(shopCtx(), draftIn(t, svc, nil).ID)
	require.NoError(t, err)

	note, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, str("s-default"), note.SenderIdentityID)
	note, err = svc.Issue(shopCtx(), note.ID)
	require.NoError(t, err)
	assert.Equal(t, str("s-default"), note.SenderIdentityID)
}
