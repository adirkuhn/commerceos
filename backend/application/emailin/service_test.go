package emailin_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appemailin "github.com/adirkuhn/commerceos/application/emailin"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func pw(s string) *string { return &s }

func input() emailin.Input {
	return emailin.Input{Enabled: true, Host: "imap.example.com", Port: 993, Security: emailin.SecurityTLS, Username: "docs@example.com", Password: pw("secret")}
}

func svc(t *testing.T, repo *memMailboxes, dialer *fakeDialer, outbox *eventrecordtest.Outbox) *appemailin.Service {
	return appemailin.NewService(mockDB(t, 3), repo, dialer, secret, outbox).WithClock(func() time.Time { return now })
}

func TestSave_EncryptsThePasswordAndKeepsItWhenLeftOut(t *testing.T) {
	repo, outbox := &memMailboxes{}, &eventrecordtest.Outbox{}

	m, err := svc(t, repo, &fakeDialer{}, outbox).Save(adminCtx(), input())

	require.NoError(t, err)
	assert.Equal(t, tenantID, m.TenantID)
	assert.Equal(t, emailin.DefaultFolder, m.Folder)
	assert.NotContains(t, repo.m.PasswordEncrypted, "secret")
	plain, err := crypto.Decrypt(secret, repo.m.PasswordEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "secret", plain)

	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "incoming.mailbox.updated", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "example.com", "no server or user in events")

	in := input()
	in.Password, in.ProcessedFolder = nil, "Done"
	_, err = svc(t, repo, &fakeDialer{}, &eventrecordtest.Outbox{}).Save(adminCtx(), in)
	require.NoError(t, err)
	plain, _ = crypto.Decrypt(secret, repo.m.PasswordEncrypted)
	assert.Equal(t, "secret", plain)
	assert.Equal(t, "Done", repo.m.ProcessedFolder)
}

func TestSave_RefusedForMembersAndBadInput(t *testing.T) {
	member := tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerUser)
	_, err := svc(t, &memMailboxes{}, &fakeDialer{}, &eventrecordtest.Outbox{}).Save(member, input())
	assert.ErrorIs(t, err, emailin.ErrForbidden)

	in := input()
	in.Password = nil
	_, err = svc(t, &memMailboxes{}, &fakeDialer{}, &eventrecordtest.Outbox{}).Save(adminCtx(), in)
	assert.ErrorIs(t, err, emailin.ErrPasswordRequired, "a new mailbox needs one")
}

func TestTest_UsesTheStoredPasswordAndTouchesNoMail(t *testing.T) {
	repo := &memMailboxes{}
	_, err := svc(t, repo, &fakeDialer{}, &eventrecordtest.Outbox{}).Save(adminCtx(), input())
	require.NoError(t, err)
	box := newBox()
	box.add(1, "m1|Hi|a.pdf")
	dialer := &fakeDialer{box: box}
	in := input()
	in.Password = nil

	require.NoError(t, svc(t, repo, dialer, &eventrecordtest.Outbox{}).Test(adminCtx(), in))

	require.Len(t, dialer.got, 1)
	assert.Equal(t, "secret", dialer.got[0].Password)
	assert.Equal(t, "INBOX", dialer.got[0].Folder)
	assert.True(t, box.closed)
	assert.Empty(t, box.done)
}

func TestTest_PassesTheServersAnswerOn(t *testing.T) {
	dialer := &fakeDialer{err: fmt.Errorf("%w: no", emailin.ErrLoginFailed)}
	err := svc(t, &memMailboxes{}, dialer, &eventrecordtest.Outbox{}).Test(adminCtx(), input())
	assert.ErrorIs(t, err, emailin.ErrLoginFailed)
}

func TestDelete(t *testing.T) {
	repo, outbox := &memMailboxes{}, &eventrecordtest.Outbox{}
	err := svc(t, repo, &fakeDialer{}, outbox).Delete(adminCtx())
	assert.ErrorIs(t, err, emailin.ErrNotFound)

	_, _ = svc(t, repo, &fakeDialer{}, outbox).Save(adminCtx(), input())
	require.NoError(t, svc(t, repo, &fakeDialer{}, outbox).Delete(adminCtx()))
	assert.Nil(t, repo.m)
}
