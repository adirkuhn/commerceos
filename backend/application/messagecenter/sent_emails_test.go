package messagecenter_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubSentEmailRepo struct {
	created   []mcDomain.SentEmail
	list      []mcDomain.SentEmail
	total     int
	gotFilter mcDomain.SentEmailFilter
	byID      map[string]mcDomain.SentEmail
	deleted   []string
	err       error
	finishErr error
	// finished is each Finish: id, status and reason.
	finished     []mcDomain.SentEmail
	export       []mcDomain.SentEmail
	erasedFor    string
	erased       int
	purgedBefore []time.Time
	purged       int
}

func (s *stubSentEmailRepo) Create(_ context.Context, e *mcDomain.SentEmail) error {
	if s.err != nil {
		return s.err
	}
	for i, c := range s.created {
		if e.DedupeKey != "" && c.DedupeKey == e.DedupeKey {
			if c.Status != mcDomain.SentEmailFailed {
				return mcDomain.ErrSentEmailDuplicate
			}
			e.ID = c.ID
			s.created[i] = *e
			return nil
		}
	}
	e.ID = fmt.Sprintf("sent-%d", len(s.created)+1)
	s.created = append(s.created, *e)
	return nil
}
func (s *stubSentEmailRepo) Finish(_ context.Context, id string, status mcDomain.SentEmailStatus, reason string, _ time.Time) error {
	if s.finishErr != nil {
		return s.finishErr
	}
	s.finished = append(s.finished, mcDomain.SentEmail{ID: id, Status: status, Reason: reason})
	for i := range s.created {
		if s.created[i].ID == id {
			s.created[i].Status = status
		}
	}
	return nil
}
func (s *stubSentEmailRepo) Export(_ context.Context, customerID string) ([]mcDomain.SentEmail, error) {
	s.gotFilter.CustomerID = customerID
	return s.export, s.err
}
func (s *stubSentEmailRepo) DeleteForCustomer(_ context.Context, customerID string) (int, error) {
	s.erasedFor = customerID
	return s.erased, s.err
}
func (s *stubSentEmailRepo) DeleteBefore(_ context.Context, cutoff time.Time) (int, error) {
	s.purgedBefore = append(s.purgedBefore, cutoff)
	return s.purged, s.err
}
func (s *stubSentEmailRepo) List(_ context.Context, f mcDomain.SentEmailFilter) ([]mcDomain.SentEmail, int, error) {
	s.gotFilter = f
	return s.list, s.total, s.err
}
func (s *stubSentEmailRepo) FindByID(_ context.Context, id string) (*mcDomain.SentEmail, error) {
	e, ok := s.byID[id]
	if !ok {
		return nil, mcDomain.ErrSentEmailNotFound
	}
	return &e, nil
}
func (s *stubSentEmailRepo) Delete(_ context.Context, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if _, ok := s.byID[id]; ok {
			out = append(out, id)
		}
	}
	s.deleted = out
	return out, s.err
}

func tenantCtx() context.Context { return tenant.AsTenant(context.Background(), "tenant-1") }

func TestRecordSentEmail_storesItForTheTenantAndRaisesAnEvent(t *testing.T) {
	repo, outbox := &stubSentEmailRepo{}, &eventrecordtest.Outbox{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 1), repo, outbox)

	err := uc.Execute(tenantCtx(), mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, Recipient: "a@b.c", Subject: "S", Status: mcDomain.SentEmailSkipped})

	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	assert.Equal(t, "tenant-1", repo.created[0].TenantID)
	assert.False(t, repo.created[0].CreatedAt.IsZero())
	require.Len(t, outbox.Events, 1)
	assert.NotContains(t, outbox.Events[0].Payload, "recipient", "addresses stay out of events")
}

func TestRecordSentEmail_withoutATenantRecordsNothing(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 0), repo, &eventrecordtest.Outbox{})

	require.NoError(t, uc.Execute(context.Background(), mcDomain.SentEmail{Status: mcDomain.SentEmailSent}))
	assert.Empty(t, repo.created)
}

type stubEmailClient struct {
	err error
	got []messaging.Message
}

func (c *stubEmailClient) Send(_ context.Context, m messaging.Message) error {
	c.got = append(c.got, m)
	return c.err
}

// recordedEmails is the history as the engine and clients see it: Keep
// saves before sending (r.err: not saved, not sent), sends a dedupe key
// once, and keeps how the send ended.
type recordedEmails struct {
	got []mcDomain.SentEmail
	err error
}

func (r *recordedEmails) Execute(_ context.Context, e mcDomain.SentEmail) error {
	r.got = append(r.got, e)
	return r.err
}

func (r *recordedEmails) Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error {
	if r.err != nil {
		return fmt.Errorf("%w: %v", appmc.ErrMessageNotSaved, r.err)
	}
	at := len(r.got)
	for i, g := range r.got {
		if e.DedupeKey != "" && g.DedupeKey == e.DedupeKey {
			if g.Status != mcDomain.SentEmailFailed {
				return mcDomain.ErrSentEmailDuplicate
			}
			at = i
		}
	}
	err := send(ctx)
	e.Status = mcDomain.SentEmailSent
	if err != nil {
		e.Status, e.Reason = mcDomain.SentEmailFailed, err.Error()
	}
	if at == len(r.got) {
		r.got = append(r.got, e)
	} else {
		r.got[at] = e
	}
	return err
}

func TestKeep_savesTheMessageAsSendingBeforeItGoesThenSent(t *testing.T) {
	repo, outbox := &stubSentEmailRepo{}, &eventrecordtest.Outbox{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 2), repo, outbox)
	ctx := tenant.WithUserID(tenantCtx(), "user-7")

	var atSend []mcDomain.SentEmail
	err := uc.Keep(ctx, mcDomain.SentEmail{Source: mcDomain.SentEmailSourcePaymentReminder, Recipient: "a@b.c", Subject: "S", HTMLBody: "<p>x</p>",
		SalesOrderID: "order-1", CustomerID: "customer-1"}, func(context.Context) error {
		atSend = append(atSend, repo.created...)
		return nil
	})

	require.NoError(t, err)
	require.Len(t, atSend, 1, "saved before it was sent")
	assert.Equal(t, mcDomain.SentEmailSending, atSend[0].Status)
	assert.Equal(t, "tenant-1", atSend[0].TenantID)
	assert.Equal(t, messaging.ChannelEmail, atSend[0].Channel)
	assert.Equal(t, "user-7", atSend[0].SentBy, "the person who sent it")
	assert.Equal(t, "order-1", atSend[0].SalesOrderID)
	assert.Equal(t, "customer-1", atSend[0].CustomerID)
	assert.Equal(t, []mcDomain.SentEmail{{ID: "sent-1", Status: mcDomain.SentEmailSent}}, repo.finished)
	require.Len(t, outbox.Events, 2)
	assert.Equal(t, "messagecenter.sent_email.recorded", outbox.Events[0].Subject)
	assert.Equal(t, "messagecenter.sent_email.sent", outbox.Events[1].Subject)
	assert.NotContains(t, outbox.Events[0].Payload, "a@b.c", "addresses stay out of events")
}

func TestKeep_aFailedSendIsKeptAsFailedWithItsError(t *testing.T) {
	repo, outbox := &stubSentEmailRepo{}, &eventrecordtest.Outbox{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 2), repo, outbox)
	boom := errors.New("550 mailbox\n unavailable")

	err := uc.Keep(tenantCtx(), mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNotification}, func(context.Context) error { return boom })

	assert.ErrorIs(t, err, boom)
	assert.Equal(t, []mcDomain.SentEmail{{ID: "sent-1", Status: mcDomain.SentEmailFailed, Reason: "550 mailbox unavailable"}}, repo.finished)
	assert.Equal(t, "messagecenter.sent_email.failed", outbox.Events[1].Subject)
}

func TestKeep_whenTheMessageCannotBeSavedItIsNotSent(t *testing.T) {
	repo := &stubSentEmailRepo{err: errors.New("db down")}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 1), repo, &eventrecordtest.Outbox{})
	sent := false

	err := uc.Keep(tenantCtx(), mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNotification}, func(context.Context) error { sent = true; return nil })

	assert.ErrorIs(t, err, appmc.ErrMessageNotSaved)
	assert.False(t, sent, "not saved, not sent")
}

func TestKeep_aMessageSavedBeforeUnderItsKeyIsNeverSentAgain(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 3), repo, &eventrecordtest.Outbox{})
	sends := 0
	send := func(context.Context) error { sends++; return nil }
	e := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, DedupeKey: "automation:event-1"}

	require.NoError(t, uc.Keep(tenantCtx(), e, send))
	err := uc.Keep(tenantCtx(), e, send)

	require.ErrorIs(t, err, mcDomain.ErrSentEmailDuplicate, "a redelivered event finds it saved")
	assert.Equal(t, 1, sends, "sent once")
}

func TestKeep_aMessageCutOffWhileItWentIsNeverSentAgain(t *testing.T) {
	repo := &stubSentEmailRepo{finishErr: errors.New("process stopped")}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 3), repo, &eventrecordtest.Outbox{})
	sends := 0
	send := func(context.Context) error { sends++; return nil }
	e := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, DedupeKey: "automation:event-1"}

	_ = uc.Keep(tenantCtx(), e, send)
	err := uc.Keep(tenantCtx(), e, send)

	require.ErrorIs(t, err, mcDomain.ErrSentEmailDuplicate)
	assert.Equal(t, 1, sends, "it may have gone: not sent again by itself")
}

func TestKeep_aFailedMessageIsTriedAgainUnderItsKey(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 4), repo, &eventrecordtest.Outbox{})
	sends := 0
	e := mcDomain.SentEmail{Source: mcDomain.SentEmailSourceAutomation, DedupeKey: "automation:event-1"}

	_ = uc.Keep(tenantCtx(), e, func(context.Context) error { sends++; return errors.New("connection refused") })
	err := uc.Keep(tenantCtx(), e, func(context.Context) error { sends++; return nil })

	require.NoError(t, err)
	assert.Equal(t, 2, sends, "it did not go the first time")
	require.Len(t, repo.created, 1, "the same message, tried again")
	assert.Equal(t, mcDomain.SentEmailSent, repo.created[0].Status)
}

func TestKeep_whenHowItEndedCannotBeSavedItStaysSending(t *testing.T) {
	repo := &stubSentEmailRepo{finishErr: errors.New("db gone")}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 2), repo, &eventrecordtest.Outbox{})

	err := uc.Keep(tenantCtx(), mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNotification}, func(context.Context) error { return nil })

	require.NoError(t, err, "the message went: not reported failed")
	require.Len(t, repo.created, 1)
	saved := repo.created[0]
	assert.Equal(t, mcDomain.SentEmailSending, saved.Status)
	assert.Equal(t, mcDomain.SentEmailUnknown, saved.StateAt(saved.CreatedAt.Add(16*time.Minute)), "shown as unknown after a crash")
}

func TestKeep_withoutATenantSendsAndSavesNothing(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 0), repo, &eventrecordtest.Outbox{})
	sent := false

	require.NoError(t, uc.Keep(context.Background(), mcDomain.SentEmail{}, func(context.Context) error { sent = true; return nil }))
	assert.True(t, sent)
	assert.Empty(t, repo.created)
}

func TestRecordSentEmail_aSkipRecordedTwiceUnderOneKeyIsKeptOnce(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewRecordSentEmailUseCase(newMockGormDB(t, 2), repo, &eventrecordtest.Outbox{})
	e := mcDomain.SentEmail{Status: mcDomain.SentEmailSkipped, DedupeKey: "automation-skip:e:r"}

	require.NoError(t, uc.Execute(tenantCtx(), e))
	require.NoError(t, uc.Execute(tenantCtx(), e))
	assert.Len(t, repo.created, 1)
}

func TestRecordingEmailClient_savesEveryEmailBeforeSendingIt(t *testing.T) {
	inner, rec := &stubEmailClient{}, &recordedEmails{}
	client := appmc.NewRecordingEmailClient(inner, rec, mcDomain.SentEmailSourceNewsletter)
	msg := messaging.Message{Channel: messaging.ChannelEmail, To: "a@b.c", Subject: "Confirm", HTMLBody: "<a>link</a>",
		Kept: messaging.Kept{CustomerID: "customer-1", SalesOrderID: "order-1"}}

	require.NoError(t, client.Send(tenantCtx(), msg))

	require.Len(t, inner.got, 1)
	assert.NotEmpty(t, inner.got[0].MessageID, "every email has its own Message-ID")
	assert.Empty(t, inner.got[0].ReceiptTo, "a newsletter asks no read receipt")
	msg.MessageID = inner.got[0].MessageID
	assert.Equal(t, []messaging.Message{msg}, inner.got)
	require.Len(t, rec.got, 1)
	assert.Equal(t, mcDomain.SentEmail{Source: mcDomain.SentEmailSourceNewsletter, Channel: messaging.ChannelEmail, Recipient: "a@b.c", Subject: "Confirm",
		HTMLBody: "<a>link</a>", Status: mcDomain.SentEmailSent, CustomerID: "customer-1", SalesOrderID: "order-1", MessageID: msg.MessageID}, rec.got[0])
}

func TestRecordingEmailClient_keepsOtherWordsWhenTheMessageSaysSo(t *testing.T) {
	inner, rec := &stubEmailClient{}, &recordedEmails{}
	client := appmc.NewRecordingEmailClient(inner, rec, mcDomain.SentEmailSourceSignInLink)

	require.NoError(t, client.Send(tenantCtx(), messaging.Message{To: "a@b.c", HTMLBody: `<a href="https://shop/login?token=secret">Sign in</a>`,
		Kept: messaging.Kept{Body: "<p>Sign-in link (not kept)</p>"}}))

	assert.Contains(t, inner.got[0].HTMLBody, "token=secret", "the customer gets the working link")
	assert.Equal(t, "<p>Sign-in link (not kept)</p>", rec.got[0].HTMLBody)
}

func TestRecordingEmailClient_recordsAFailureAndStillReturnsIt(t *testing.T) {
	boom := errors.New("550 mailbox unavailable")
	rec := &recordedEmails{}
	client := appmc.NewRecordingEmailClient(&stubEmailClient{err: boom}, rec, mcDomain.SentEmailSourceNotification)

	err := client.Send(tenantCtx(), messaging.Message{To: "a@b.c", HTMLBody: "<p/>"})

	assert.ErrorIs(t, err, boom)
	require.Len(t, rec.got, 1)
	assert.Equal(t, mcDomain.SentEmailFailed, rec.got[0].Status)
	assert.Equal(t, "550 mailbox unavailable", rec.got[0].Reason)
}

func TestRecordingEmailClient_anEmailThatCannotBeSavedIsNotSent(t *testing.T) {
	inner := &stubEmailClient{}
	client := appmc.NewRecordingEmailClient(inner, &recordedEmails{err: errors.New("db down")}, mcDomain.SentEmailSourceNewsletter)

	assert.ErrorIs(t, client.Send(tenantCtx(), messaging.Message{To: "a@b.c"}), appmc.ErrMessageNotSaved)
	assert.Empty(t, inner.got)
}

func TestRecordingEmailClient_plainTextBodyIsKept(t *testing.T) {
	rec := &recordedEmails{}
	client := appmc.NewRecordingEmailClient(&stubEmailClient{}, rec, mcDomain.SentEmailSourceNotification)

	require.NoError(t, client.Send(tenantCtx(), messaging.Message{To: "a@b.c", Body: "plain <text>"}))

	assert.Equal(t, "<pre>plain &lt;text&gt;</pre>", rec.got[0].HTMLBody)
}

func TestListSentEmails(t *testing.T) {
	repo := &stubSentEmailRepo{list: []mcDomain.SentEmail{{ID: "a"}}, total: 7}
	uc := appmc.NewListSentEmailsUseCase(newMockGormDB(t, 1), repo)

	page, err := uc.Execute(tenantCtx(), mcDomain.SentEmailFilter{Status: mcDomain.SentEmailFailed, PerPage: 500})

	require.NoError(t, err)
	assert.Equal(t, 7, page.Total)
	assert.Equal(t, 1, page.Page)
	assert.Equal(t, 200, page.PerPage)
	assert.Len(t, page.Items, 1)
	assert.Equal(t, mcDomain.SentEmailFailed, repo.gotFilter.Status)
}

func TestListSentEmails_rejectsUnknownFilters(t *testing.T) {
	uc := appmc.NewListSentEmailsUseCase(newMockGormDB(t, 0), &stubSentEmailRepo{})

	_, err := uc.Execute(tenantCtx(), mcDomain.SentEmailFilter{Status: "bounced"})
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailFilter)
	_, err = uc.Execute(tenantCtx(), mcDomain.SentEmailFilter{Source: "fax"})
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailFilter)
	_, err = uc.Execute(tenantCtx(), mcDomain.SentEmailFilter{Channel: "pigeon"})
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailFilter)
}

func TestListSentEmails_passesTheOrderCustomerAndChannelFilters(t *testing.T) {
	repo := &stubSentEmailRepo{}
	uc := appmc.NewListSentEmailsUseCase(newMockGormDB(t, 1), repo)

	_, err := uc.Execute(tenantCtx(), mcDomain.SentEmailFilter{Channel: messaging.ChannelWhatsApp, SalesOrderID: "o", CustomerID: "c"})

	require.NoError(t, err)
	assert.Equal(t, messaging.ChannelWhatsApp, repo.gotFilter.Channel)
	assert.Equal(t, "o", repo.gotFilter.SalesOrderID)
	assert.Equal(t, "c", repo.gotFilter.CustomerID)
}

func TestGetSentEmail(t *testing.T) {
	repo := &stubSentEmailRepo{byID: map[string]mcDomain.SentEmail{"a": {ID: "a", HTMLBody: "<p>x</p>"}}}
	uc := appmc.NewGetSentEmailUseCase(newMockGormDB(t, 2), repo)

	e, err := uc.Execute(tenantCtx(), "a")
	require.NoError(t, err)
	assert.Equal(t, "<p>x</p>", e.HTMLBody)

	_, err = uc.Execute(tenantCtx(), "missing")
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound)
}

func TestDeleteSentEmails(t *testing.T) {
	repo := &stubSentEmailRepo{byID: map[string]mcDomain.SentEmail{"a": {ID: "a"}, "b": {ID: "b"}}}
	outbox := &eventrecordtest.Outbox{}
	uc := appmc.NewDeleteSentEmailsUseCase(newMockGormDB(t, 1), repo, outbox)

	n, err := uc.Execute(tenantCtx(), []string{"a", "b", "gone"})

	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Len(t, outbox.Events, 2, "one deleted event per removed entry")
}

func TestDeleteSentEmails_errors(t *testing.T) {
	uc := appmc.NewDeleteSentEmailsUseCase(newMockGormDB(t, 1), &stubSentEmailRepo{}, &eventrecordtest.Outbox{})

	_, err := uc.Execute(tenantCtx(), nil)
	assert.ErrorIs(t, err, mcDomain.ErrNoSentEmailsGiven)

	_, err = uc.Execute(tenantCtx(), []string{"gone"})
	assert.ErrorIs(t, err, mcDomain.ErrSentEmailNotFound, "deleting a single missing entry is a 404")
}

type stubFactory struct{ client messaging.Client }

func (f stubFactory) NewClient(_, _, _, _, _ string) messaging.Client { return f.client }

func TestRecordingEmailClientFactory_wrapsEveryClientItMakes(t *testing.T) {
	inner, rec := &stubEmailClient{}, &recordedEmails{}
	factory := appmc.NewRecordingEmailClientFactory(stubFactory{client: inner}, rec, mcDomain.SentEmailSourceNotification)

	client := factory.NewClient("smtp.example.com", "587", "u", "p", "from@example.com")
	require.NoError(t, client.Send(tenantCtx(), messaging.Message{To: "a@b.c", HTMLBody: "<p/>"}))

	assert.Len(t, inner.got, 1)
	require.Len(t, rec.got, 1)
	assert.Equal(t, mcDomain.SentEmailSourceNotification, rec.got[0].Source)
}
