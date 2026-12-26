package messagecenter

import (
	"context"
	"fmt"
	"html"
	"log"
	"time"

	"errors"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// ErrMessageNotSaved: the message could not be saved before it was sent,
// so it was not sent.
var ErrMessageNotSaved = errors.New("message not saved, not sent")

// RecordSentEmailUseCase keeps the shop's sent-message history: every
// message is saved before it is sent (Keep), and a skipped automation
// email is recorded as such (Execute).
type RecordSentEmailUseCase struct {
	db     *gorm.DB
	repo   mcDomain.SentEmailRepository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewRecordSentEmailUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository, outbox eventrecord.Enqueuer) *RecordSentEmailUseCase {
	return &RecordSentEmailUseCase{db: db, repo: repo, outbox: outbox, now: time.Now}
}

// Execute records e, a message that is not going out (a skip), for the
// tenant in ctx. Without a tenant (a platform email) there is no history
// to add it to: it logs and records nothing. One recorded before under
// the same dedupe key is not recorded twice.
func (uc *RecordSentEmailUseCase) Execute(ctx context.Context, e mcDomain.SentEmail) error {
	if err := uc.save(ctx, &e); err != nil && !errors.Is(err, mcDomain.ErrSentEmailDuplicate) {
		return fmt.Errorf("recordSentEmail: %w", err)
	}
	return nil
}

// Keep saves e as sending for the tenant in ctx, then runs send, then
// saves how it ended (sent, or failed with send's error) and returns
// send's error.
//
//   - When e cannot be saved, send does not run: ErrMessageNotSaved.
//   - When the shop saved a message under e's DedupeKey before (a
//     redelivered event) that went, is going or was cut off halfway
//     (unknown), send does not run: mcDomain.ErrSentEmailDuplicate. It
//     is never sent twice. One that failed -- it did not go -- is tried
//     again.
//   - When how it ended cannot be saved (or the process stops while it
//     goes), it stays sending, is shown as unknown after a while and is
//     never sent again by itself.
//
// Without a tenant (a platform email) there is no history: send runs
// and nothing is saved.
func (uc *RecordSentEmailUseCase) Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error {
	if tenant.IDFromContext(ctx) == "" {
		log.Printf("sent messages: %s message has no tenant, not added to any history", e.Source)
		return send(ctx)
	}
	e.Status, e.Reason = mcDomain.SentEmailSending, ""
	if err := uc.save(ctx, &e); err != nil {
		if errors.Is(err, mcDomain.ErrSentEmailDuplicate) {
			log.Printf("sent messages: %s message %s saved before, not sent again", e.Source, e.DedupeKey)
			return fmt.Errorf("keepSentMessage: %w", err)
		}
		return fmt.Errorf("keepSentMessage: %w: %v", ErrMessageNotSaved, err)
	}
	sendErr := send(ctx)
	status, action, reason := mcDomain.SentEmailSent, events.SentEmailSent, ""
	if sendErr != nil {
		status, action, reason = mcDomain.SentEmailFailed, events.SentEmailFailed, sendstate.FailReason(sendErr)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.repo.Finish(ctx, e.ID, status, reason, uc.now()); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, action, e.ID, eventrecord.Data{"source": string(e.Source), "channel": string(e.Channel)})
	})
	if err != nil {
		log.Printf("sent messages: %s message %s %s, not saved: %v", e.Source, e.ID, status, err)
	}
	return sendErr
}

// save stores e for the tenant in ctx in its own committed transaction,
// with its recorded event.
func (uc *RecordSentEmailUseCase) save(ctx context.Context, e *mcDomain.SentEmail) error {
	tenantID := tenant.IDFromContext(ctx)
	if tenantID == "" {
		log.Printf("recordSentEmail: %s email %q has no tenant, not added to any history", e.Source, e.Subject)
		return nil
	}
	e.TenantID = tenantID
	if e.Channel == "" {
		e.Channel = messaging.ChannelEmail
	}
	if e.SentBy == "" {
		e.SentBy = tenant.UserIDFromContext(ctx)
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = uc.now()
	}
	return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.repo.Create(ctx, e); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.SentEmailRecorded, e.ID, eventrecord.Data{
			"source": string(e.Source), "channel": string(e.Channel), "status": string(e.Status), "trigger_subject": e.TriggerSubject,
		})
	})
}

// sentEmailRecorder records a skipped message.
type sentEmailRecorder interface {
	Execute(ctx context.Context, e mcDomain.SentEmail) error
}

// sentMessageKeeper is RecordSentEmailUseCase.Keep narrowed to point of
// use.
type sentMessageKeeper interface {
	Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error
}

// sentHistory is both, what the automation engine needs.
type sentHistory interface {
	sentEmailRecorder
	sentMessageKeeper
}

// RecordingEmailClient is a messaging.Client that saves every email in
// the tenant's history, as source, before sending it (see Keep): an
// email that cannot be saved is not sent (ErrMessageNotSaved). The
// message's Kept links it to its order and customer and can keep other
// words than those sent. Wrap the email client of any module with it.
type RecordingEmailClient struct {
	inner  messaging.Client
	keeper sentMessageKeeper
	source mcDomain.SentEmailSource
}

func NewRecordingEmailClient(inner messaging.Client, keeper sentMessageKeeper, source mcDomain.SentEmailSource) *RecordingEmailClient {
	return &RecordingEmailClient{inner: inner, keeper: keeper, source: source}
}

var _ messaging.Client = (*RecordingEmailClient)(nil)

var _ messaging.SenderAddresser = (*RecordingEmailClient)(nil)

// SenderAddress is the address the client it wraps sends as.
func (c *RecordingEmailClient) SenderAddress(ctx context.Context) (string, error) {
	return messaging.SenderAddressOf(ctx, c.inner)
}

// Send gives msg its Message-ID (kept with it), saves it and sends it.
// None of the kinds sent through it ask for a read receipt (see
// SentEmailSource.AsksReadReceipt).
func (c *RecordingEmailClient) Send(ctx context.Context, msg messaging.Message) error {
	var stamper *ReadReceiptStamper // no settings: Message-ID only
	msg = stamper.Stamp(ctx, c.inner, c.source, false, msg)
	send := func(ctx context.Context) error { return c.inner.Send(ctx, msg) }
	if c.keeper == nil {
		return send(ctx)
	}
	return c.keeper.Keep(ctx, KeptEmail(c.source, msg), send)
}

// KeptEmail is how an email is saved in the history: its HTML (or a
// plain-text body kept readable as HTML), unless the message keeps other
// words, with the links it carries.
func KeptEmail(source mcDomain.SentEmailSource, msg messaging.Message) mcDomain.SentEmail {
	body := msg.Kept.Body
	if body == "" {
		body = historyBody(msg)
	}
	return mcDomain.SentEmail{Source: source, Channel: messaging.ChannelEmail, Recipient: msg.To, Subject: msg.Subject, HTMLBody: body,
		SalesOrderID: msg.Kept.SalesOrderID, CustomerID: msg.Kept.CustomerID, MessageID: msg.MessageID}
}

// historyBody is what the history shows: the HTML, or a plain-text body
// kept readable as HTML.
func historyBody(msg messaging.Message) string {
	if msg.HTMLBody != "" || msg.Body == "" {
		return msg.HTMLBody
	}
	return "<pre>" + html.EscapeString(msg.Body) + "</pre>"
}

func recordBestEffort(ctx context.Context, recorder sentEmailRecorder, e mcDomain.SentEmail) {
	if recorder == nil {
		return
	}
	if err := recorder.Execute(ctx, e); err != nil {
		log.Printf("sent email history: %s email to %s not recorded: %v", e.Source, e.Recipient, err)
	}
}

// SentEmailPage is one page of the history.
type SentEmailPage struct {
	Items   []mcDomain.SentEmail
	Total   int
	Page    int
	PerPage int
}

type ListSentEmailsUseCase struct {
	db   *gorm.DB
	repo mcDomain.SentEmailRepository
}

func NewListSentEmailsUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository) *ListSentEmailsUseCase {
	return &ListSentEmailsUseCase{db: db, repo: repo}
}

func (uc *ListSentEmailsUseCase) Execute(ctx context.Context, f mcDomain.SentEmailFilter) (*SentEmailPage, error) {
	if (f.Status != "" && !f.Status.Valid()) || (f.Source != "" && !f.Source.Valid()) || !validChannel(f.Channel) {
		return nil, fmt.Errorf("listSentEmails: %w", mcDomain.ErrSentEmailFilter)
	}
	f = f.Normalized()
	page := SentEmailPage{Page: f.Page, PerPage: f.PerPage}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		page.Items, page.Total, err = uc.repo.List(ctx, f)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listSentEmails: %w", err)
	}
	return &page, nil
}

type GetSentEmailUseCase struct {
	db   *gorm.DB
	repo mcDomain.SentEmailRepository
}

func NewGetSentEmailUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository) *GetSentEmailUseCase {
	return &GetSentEmailUseCase{db: db, repo: repo}
}

func (uc *GetSentEmailUseCase) Execute(ctx context.Context, id string) (*mcDomain.SentEmail, error) {
	var e *mcDomain.SentEmail
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		e, err = uc.repo.FindByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getSentEmail: %w", err)
	}
	return e, nil
}

// DeleteSentEmailsUseCase removes entries from the history -- the only
// way they go: the history is kept until the tenant deletes it.
type DeleteSentEmailsUseCase struct {
	db     *gorm.DB
	repo   mcDomain.SentEmailRepository
	outbox eventrecord.Enqueuer
}

func NewDeleteSentEmailsUseCase(db *gorm.DB, repo mcDomain.SentEmailRepository, outbox eventrecord.Enqueuer) *DeleteSentEmailsUseCase {
	return &DeleteSentEmailsUseCase{db: db, repo: repo, outbox: outbox}
}

// Execute deletes ids and returns how many it removed. Ids already gone
// are ignored, except a single one, which is ErrSentEmailNotFound.
func (uc *DeleteSentEmailsUseCase) Execute(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, fmt.Errorf("deleteSentEmails: %w", mcDomain.ErrNoSentEmailsGiven)
	}
	var deleted []string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if deleted, err = uc.repo.Delete(ctx, ids); err != nil {
			return err
		}
		if len(ids) == 1 && len(deleted) == 0 {
			return mcDomain.ErrSentEmailNotFound
		}
		for _, id := range deleted {
			if err := eventrecord.Record(ctx, uc.outbox, events.SentEmailDeleted, id, eventrecord.Data{}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("deleteSentEmails: %w", err)
	}
	return len(deleted), nil
}

// RecordingEmailClientFactory makes clients that record what they send
// (see RecordingEmailClient) -- for modules that build a client per
// tenant email connection.
type RecordingEmailClientFactory struct {
	inner  messaging.EmailClientFactory
	keeper sentMessageKeeper
	source mcDomain.SentEmailSource
}

func NewRecordingEmailClientFactory(inner messaging.EmailClientFactory, keeper sentMessageKeeper, source mcDomain.SentEmailSource) *RecordingEmailClientFactory {
	return &RecordingEmailClientFactory{inner: inner, keeper: keeper, source: source}
}

var _ messaging.EmailClientFactory = (*RecordingEmailClientFactory)(nil)

func (f *RecordingEmailClientFactory) NewClient(host, port, username, password, from string) messaging.Client {
	return NewRecordingEmailClient(f.inner.NewClient(host, port, username, password, from), f.keeper, f.source)
}
