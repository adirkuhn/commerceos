package quotes_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
)

// workflowSenders is the stub workflow default: by customer id ("" for none).
type workflowSenders map[string]*string

func (w workflowSenders) ForCustomer(_ context.Context, customerID *string) (*string, error) {
	key := ""
	if customerID != nil {
		key = *customerID
	}
	return w[key], nil
}

// usable is a stub senders.Checker: known ids, true when archived.
type usable map[string]bool

func (u usable) Usable(_ context.Context, id *string) error {
	if id == nil {
		return nil
	}
	archived, ok := u[*id]
	switch {
	case !ok:
		return senders.ErrNotFound
	case archived:
		return senders.ErrArchived
	}
	return nil
}

func TestFinaliseQuote_fixesItsWorkflowsSender(t *testing.T) {
	draft := saved()
	draft.Number, draft.Customer = 0, &quotes.CustomerRef{ID: "c-1"}
	repo := newStubRepo(draft)
	outlet := "s1"

	q, err := appquotes.NewFinaliseQuoteUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).
		WithSenders(workflowSenders{"c-1": &outlet, "": nil}).Execute(ctxFor(), "q-1")

	require.NoError(t, err)
	assert.Equal(t, &outlet, q.SenderIdentityID)
	assert.Equal(t, &outlet, repo.updated[0].SenderIdentityID)
}

func TestFinaliseQuote_keepsItsOwnSender(t *testing.T) {
	draft := saved()
	draft.Number = 0
	own, outlet := "s2", "s1"
	draft.SenderIdentityID = &own
	repo := newStubRepo(draft)

	q, err := appquotes.NewFinaliseQuoteUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).
		WithSenders(workflowSenders{"c-1": &outlet}).Execute(ctxFor(), "q-1")

	require.NoError(t, err)
	assert.Equal(t, &own, q.SenderIdentityID)
}

func TestSetQuoteSender(t *testing.T) {
	draft := saved()
	draft.Number = 0
	repo, outbox := newStubRepo(draft), &eventrecordtest.Outbox{}
	uc := appquotes.NewSetQuoteSenderUseCase(newMockGormDBN(t, 2), repo, outbox, usable{"s1": false})

	outlet := "s1"
	q, err := uc.Execute(ctxFor(), "q-1", &outlet)
	require.NoError(t, err)
	assert.Equal(t, &outlet, q.SenderIdentityID)
	require.Len(t, repo.updated, 1)

	repo.byID["q-1"].SenderIdentityID = &outlet
	_, err = uc.Execute(ctxFor(), "q-1", &outlet)
	require.NoError(t, err)
	assert.Len(t, repo.updated, 1, "the same pick saves nothing")

	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "quotes.quote.updated", e.Subject)
	assert.Equal(t, map[string][2]any{"sender_identity_id": {nil, "s1"}}, e.Changes())
}

func TestSetQuoteSender_refused(t *testing.T) {
	draft := saved()
	draft.ID, draft.Number = "q-2", 0
	repo, outbox := newStubRepo(saved(), draft), &eventrecordtest.Outbox{}
	uc := appquotes.NewSetQuoteSenderUseCase(newMockGormDBN(t, 3), repo, outbox, usable{"old": true})

	outlet, old := "s1", "old"
	_, err := uc.Execute(ctxFor(), "q-1", &outlet)
	assert.ErrorIs(t, err, senders.ErrFixed, "a final quote keeps its sender")
	_, err = uc.Execute(ctxFor(), "q-2", &old)
	assert.ErrorIs(t, err, senders.ErrArchived)
	_, err = uc.Execute(ctxFor(), "q-2", &outlet)
	assert.ErrorIs(t, err, senders.ErrNotFound)
	assert.Empty(t, repo.updated)
	assert.Empty(t, outbox.Events)
}
