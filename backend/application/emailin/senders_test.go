package emailin_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appemailin "github.com/adirkuhn/commerceos/application/emailin"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func senderSvc(t *testing.T, outbox *eventrecordtest.Outbox) *appemailin.Service {
	return appemailin.NewService(mockDB(t, 10), &memMailboxes{}, &fakeDialer{}, secret, outbox)
}

func TestIgnoreList_AddListRemove(t *testing.T) {
	senders, outbox := &fakeSenders{}, &eventrecordtest.Outbox{}
	s := senderSvc(t, outbox).WithSenders(senders, &fakeSkipped{})

	got, err := s.IgnoreSender(adminCtx(), " News <News@Shop.example> ")
	require.NoError(t, err)
	assert.Equal(t, "news@shop.example", got.Sender)
	_, err = s.IgnoreSender(adminCtx(), "@ads.example")
	require.NoError(t, err)

	list, err := s.IgnoredSenders(adminCtx())
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "ads.example", list[1].Sender)
	assert.True(t, list[1].IsDomain())

	_, err = s.IgnoreSender(adminCtx(), "not a sender")
	assert.ErrorIs(t, err, emailin.ErrInvalidSender)

	require.NoError(t, s.UnignoreSender(adminCtx(), got.ID))
	assert.ErrorIs(t, s.UnignoreSender(adminCtx(), got.ID), emailin.ErrSenderNotFound)
	list, err = s.IgnoredSenders(adminCtx())
	require.NoError(t, err)
	assert.Len(t, list, 1)

	require.Len(t, outbox.Events, 3)
	assert.Equal(t, "incoming.sender.ignored", outbox.Events[0].Subject)
	assert.Equal(t, "incoming.sender.unignored", outbox.Events[2].Subject)
	assert.NotContains(t, fmt.Sprint(outbox.Events[0].Payload), "shop.example", "never the address")
}

func TestSkippedMails_AreListed(t *testing.T) {
	skipped := &fakeSkipped{got: []emailin.Skipped{{Subject: "Security alert", Reason: emailin.SkipNotABill}}}
	s := senderSvc(t, &eventrecordtest.Outbox{}).WithSenders(&fakeSenders{}, skipped)

	list, err := s.SkippedMails(adminCtx())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "Security alert", list[0].Subject)
}

func TestIgnoreList_OwnersAndAdminsOnly(t *testing.T) {
	s := senderSvc(t, &eventrecordtest.Outbox{}).WithSenders(&fakeSenders{}, &fakeSkipped{})
	staff := tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerUser)

	_, err := s.IgnoredSenders(staff)
	assert.ErrorIs(t, err, emailin.ErrForbidden)
	_, err = s.IgnoreSender(staff, "a@example.com")
	assert.ErrorIs(t, err, emailin.ErrForbidden)
	assert.ErrorIs(t, s.UnignoreSender(staff, "x"), emailin.ErrForbidden)
	_, err = s.SkippedMails(staff)
	assert.ErrorIs(t, err, emailin.ErrForbidden)
}
