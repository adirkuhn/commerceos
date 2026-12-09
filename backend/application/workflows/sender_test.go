package workflows_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// identities is a stub senders.Checker: known ids, some archived.
type identities map[string]bool

func (i identities) Usable(_ context.Context, id *string) error {
	if id == nil {
		return nil
	}
	archived, ok := i[*id]
	switch {
	case !ok:
		return senders.ErrNotFound
	case archived:
		return senders.ErrArchived
	}
	return nil
}

func storedWorkflow(repo *stubRepo) *workflows.Workflow {
	w := &workflows.Workflow{ID: "w1", TenantID: "t-1", Name: "Main", IsDefault: true}
	repo.byID[w.ID] = w
	return w
}

func TestSetSenderIdentity(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	storedWorkflow(repo)
	svc := appworkflows.NewService(mockDB(t, 3), repo, outbox).WithSenders(identities{"s1": false})

	outlet := "s1"
	w, err := svc.SetSenderIdentity(ctx(), "w1", &outlet)
	require.NoError(t, err)
	assert.Equal(t, &outlet, w.SenderIdentityID)
	assert.Equal(t, &outlet, repo.byID["w1"].SenderIdentityID)

	_, err = svc.SetSenderIdentity(ctx(), "w1", &outlet)
	require.NoError(t, err, "the same pick again changes nothing")

	empty := ""
	w, err = svc.SetSenderIdentity(ctx(), "w1", &empty)
	require.NoError(t, err)
	assert.Nil(t, w.SenderIdentityID, "back to the company profile")

	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "settings.invoice_workflow.updated", outbox.Events[0].Subject)
	assert.Equal(t, map[string][2]any{"sender_identity_id": {nil, "s1"}}, outbox.Events[0].Changes())
}

func TestSetSenderIdentity_refused(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	storedWorkflow(repo)
	svc := appworkflows.NewService(mockDB(t, 3), repo, outbox).WithSenders(identities{"old": true})

	old, missing := "old", "missing"
	_, err := svc.SetSenderIdentity(ctx(), "w1", &old)
	assert.ErrorIs(t, err, senders.ErrArchived)
	_, err = svc.SetSenderIdentity(ctx(), "w1", &missing)
	assert.ErrorIs(t, err, senders.ErrNotFound)
	_, err = svc.SetSenderIdentity(ctx(), "nope", nil)
	assert.ErrorIs(t, err, workflows.ErrNotFound)
	assert.Nil(t, repo.byID["w1"].SenderIdentityID)
	assert.Empty(t, outbox.Events)
}
