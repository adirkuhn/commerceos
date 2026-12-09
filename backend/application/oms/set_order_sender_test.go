package oms_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/senders"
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

func TestSetOrderSender(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(o *omsDomain.SalesOrder) { o.Status = omsDomain.SalesOrderStatusCompleted })}
	outbox := &eventrecordtest.Outbox{}
	outlet := "s1"

	err := appoms.NewSetOrderSenderUseCase(newMockGormDB(t), repo, outbox, senderPicks{"s1": false}).
		Execute(context.Background(), "sales-order-1", &outlet)

	require.NoError(t, err)
	assert.Equal(t, &outlet, repo.gotUpdateFields["sender_identity_id"])
	assert.Len(t, repo.gotUpdateFields, 2, "only the sender and the time it changed")
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "oms.sales_order.sender_identity_changed", e.Subject)
	assert.Equal(t, map[string][2]any{"sender_identity_id": {nil, "s1"}}, e.Changes())
}

func TestSetOrderSender_refused(t *testing.T) {
	repo := &stubSalesOrderRepo{findByIDResult: existingOrder(func(*omsDomain.SalesOrder) {})}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewSetOrderSenderUseCase(newMockGormDBN(t, 2), repo, outbox, senderPicks{"old": true})

	old, missing := "old", "missing"
	assert.ErrorIs(t, uc.Execute(context.Background(), "sales-order-1", &old), senders.ErrArchived)
	assert.ErrorIs(t, uc.Execute(context.Background(), "sales-order-1", &missing), senders.ErrNotFound)
	assert.Nil(t, repo.gotUpdateFields)
	assert.Empty(t, outbox.Events)
}
