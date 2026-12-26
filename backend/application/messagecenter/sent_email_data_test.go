package messagecenter_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type stubSentEmailSettingsRepo struct {
	current   mcDomain.SentEmailSettings
	saved     []mcDomain.SentEmailSettings
	keepDays  []mcDomain.SentEmailSettings
	err       error
	listedAll bool
}

func (s *stubSentEmailSettingsRepo) Get(context.Context) (mcDomain.SentEmailSettings, error) {
	return s.current, s.err
}
func (s *stubSentEmailSettingsRepo) Save(_ context.Context, in mcDomain.SentEmailSettings) error {
	s.saved = append(s.saved, in)
	return s.err
}
func (s *stubSentEmailSettingsRepo) WithKeepDays(context.Context) ([]mcDomain.SentEmailSettings, error) {
	s.listedAll = true
	return s.keepDays, s.err
}

func days(n int) *int { return &n }

func TestExportSentEmails_isTheCustomersMessagesWithTheirContent(t *testing.T) {
	repo := &stubSentEmailRepo{export: []mcDomain.SentEmail{{ID: "a", HTMLBody: "<p>hi</p>"}}}
	uc := appmc.NewExportSentEmailsUseCase(newMockGormDB(t, 1), repo)

	got, err := uc.Execute(tenantCtx(), "customer-1")

	require.NoError(t, err)
	assert.Equal(t, "customer-1", repo.gotFilter.CustomerID)
	assert.Equal(t, repo.export, got)

	_, err = appmc.NewExportSentEmailsUseCase(newMockGormDB(t, 0), repo).Execute(tenantCtx(), " ")
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailCustomer)
}

func TestEraseSentEmails_deletesTheCustomersMessagesAndSaysSo(t *testing.T) {
	repo, outbox := &stubSentEmailRepo{erased: 3}, &eventrecordtest.Outbox{}
	uc := appmc.NewEraseSentEmailsUseCase(newMockGormDB(t, 1), repo, outbox)

	n, err := uc.Execute(tenantCtx(), "customer-1")

	require.NoError(t, err)
	assert.Equal(t, 3, n)
	assert.Equal(t, "customer-1", repo.erasedFor)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, "messagecenter.customer_sent_emails.erased", outbox.Events[0].Subject)

	_, err = appmc.NewEraseSentEmailsUseCase(newMockGormDB(t, 0), repo, outbox).Execute(tenantCtx(), "")
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailCustomer)
}

func TestEraseSentEmails_aRepositoryErrorIsReturned(t *testing.T) {
	repo := &stubSentEmailRepo{err: errors.New("db down")}
	_, err := appmc.NewEraseSentEmailsUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{}).Execute(tenantCtx(), "customer-1")
	assert.Error(t, err)
}

func TestSentEmailSettings_getAndUpdate(t *testing.T) {
	repo, outbox := &stubSentEmailSettingsRepo{}, &eventrecordtest.Outbox{}
	got, err := appmc.NewGetSentEmailSettingsUseCase(newMockGormDB(t, 1), repo).Execute(tenantCtx())
	require.NoError(t, err)
	assert.Nil(t, got.KeepDays, "kept forever by default")

	uc := appmc.NewUpdateSentEmailSettingsUseCase(newMockGormDB(t, 2), repo, outbox)
	got, err = uc.Execute(tenantCtx(), mcDomain.SentEmailSettings{KeepDays: days(365)})
	require.NoError(t, err)
	assert.Equal(t, 365, *got.KeepDays)
	assert.Equal(t, "tenant-1", repo.saved[0].TenantID)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, "messagecenter.sent_email_settings.updated", outbox.Events[0].Subject)

	repo.current = mcDomain.SentEmailSettings{KeepDays: days(365)}
	_, err = uc.Execute(tenantCtx(), mcDomain.SentEmailSettings{KeepDays: days(365)})
	require.NoError(t, err)
	assert.Len(t, outbox.Events, 1, "nothing changed, no event")
}

func TestUpdateSentEmailSettings_rejectsKeepDaysOutOfRange(t *testing.T) {
	uc := appmc.NewUpdateSentEmailSettingsUseCase(newMockGormDB(t, 0), &stubSentEmailSettingsRepo{}, &eventrecordtest.Outbox{})
	for _, d := range []int{0, -1, mcDomain.MaxKeepDays + 1} {
		_, err := uc.Execute(tenantCtx(), mcDomain.SentEmailSettings{KeepDays: days(d)})
		assert.ErrorIs(t, err, mcDomain.ErrSentEmailKeepDays, d)
	}
}

func TestPurgeSentEmails_deletesEachShopsMessagesOlderThanItKeepsThem(t *testing.T) {
	now := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	repo, outbox := &stubSentEmailRepo{purged: 4}, &eventrecordtest.Outbox{}
	settings := &stubSentEmailSettingsRepo{keepDays: []mcDomain.SentEmailSettings{
		{TenantID: "tenant-1", KeepDays: days(30)}, {TenantID: "tenant-2", KeepDays: days(1)},
	}}
	uc := appmc.NewPurgeSentEmailsUseCase(newMockGormDB(t, 3), repo, settings, outbox, func() time.Time { return now })

	require.NoError(t, uc.Run(context.Background()))

	assert.True(t, settings.listedAll)
	assert.Equal(t, []time.Time{now.AddDate(0, 0, -30), now.AddDate(0, 0, -1)}, repo.purgedBefore)
	require.Len(t, outbox.Events, 2, "one purged event per shop that lost messages")
	assert.Equal(t, "messagecenter.sent_email_history.purged", outbox.Events[0].Subject)
}

func TestPurgeSentEmails_nothingOldEnoughRaisesNoEvent(t *testing.T) {
	repo, outbox := &stubSentEmailRepo{}, &eventrecordtest.Outbox{}
	settings := &stubSentEmailSettingsRepo{keepDays: []mcDomain.SentEmailSettings{{TenantID: "tenant-1", KeepDays: days(30)}}}
	uc := appmc.NewPurgeSentEmailsUseCase(newMockGormDB(t, 2), repo, settings, outbox, time.Now)

	require.NoError(t, uc.Run(context.Background()))
	assert.Empty(t, outbox.Events)
}

func TestPurgeSentEmails_aShopThatFailsDoesNotStopTheOthers(t *testing.T) {
	repo := &stubSentEmailRepo{err: errors.New("db down")}
	settings := &stubSentEmailSettingsRepo{keepDays: []mcDomain.SentEmailSettings{{TenantID: "t1", KeepDays: days(1)}, {TenantID: "t2", KeepDays: days(1)}}}
	uc := appmc.NewPurgeSentEmailsUseCase(newMockGormDB(t, 3), repo, settings, &eventrecordtest.Outbox{}, time.Now)

	assert.Error(t, uc.Run(context.Background()))
	assert.Len(t, repo.purgedBefore, 2)
}

func TestSentEmailSettings_cutoff(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	_, ok := mcDomain.SentEmailSettings{}.Cutoff(now)
	assert.False(t, ok, "forever keeps all")
	c, ok := mcDomain.SentEmailSettings{KeepDays: days(7)}.Cutoff(now)
	assert.True(t, ok)
	assert.Equal(t, now.AddDate(0, 0, -7), c)
}
