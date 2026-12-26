package messagecenter

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ReadReceiptStamper readies an email before it is saved and sent: its
// own Message-ID, and -- for a kind that asks (SentEmailSource
// .AsksReadReceipt) when the shop has not switched them off -- the
// request for a read receipt.
type ReadReceiptStamper struct {
	db       *gorm.DB
	settings mcDomain.ReadReceiptSettingsRepository
}

func NewReadReceiptStamper(db *gorm.DB, settings mcDomain.ReadReceiptSettingsRepository) *ReadReceiptStamper {
	return &ReadReceiptStamper{db: db, settings: settings}
}

// Stamp gives msg, an email of source going out through client, a
// Message-ID on the domain it goes out from (unless it has one) and
// asks for a read receipt when its kind and the shop's settings say so.
// toCustomer: it goes to the customer the message is about. A nil
// stamper, a platform email (no tenant), or one whose sender or settings
// cannot be read gets its Message-ID only (logged): it still goes, just
// without asking.
func (s *ReadReceiptStamper) Stamp(ctx context.Context, client messaging.Client, source mcDomain.SentEmailSource, toCustomer bool,
	msg messaging.Message) messaging.Message {
	connFrom, err := messaging.SenderAddressOf(ctx, client)
	if err != nil {
		log.Printf("read receipts: %s email: the sender's address is not known: %v", source, err)
	}
	msg = messaging.WithMessageID(connFrom, msg)
	asks := source.AsksReadReceipt(toCustomer)
	if s == nil || !asks || tenant.IDFromContext(ctx) == "" {
		return msg
	}
	sender := messaging.FromAddress(connFrom, msg)
	var settings mcDomain.ReadReceiptSettings
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		settings, err = s.settings.Get(ctx)
		return err
	})
	if err != nil {
		log.Printf("read receipts: %s email: settings not read, no receipt asked: %v", source, err)
		return msg
	}
	msg.ReceiptTo = settings.ReceiptTo(asks, sender)
	return msg
}

// RecordReadReceiptUseCase takes a read receipt that came back to the
// shop's mailbox (email-in): the email it is about, found by its
// Message-ID, is marked read by the recipient the receipt is from when
// the receipt says displayed. A second receipt changes nothing.
type RecordReadReceiptUseCase struct {
	db     *gorm.DB
	repo   mcDomain.ReadReceiptRepository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewRecordReadReceiptUseCase(db *gorm.DB, repo mcDomain.ReadReceiptRepository, outbox eventrecord.Enqueuer, now func() time.Time) *RecordReadReceiptUseCase {
	if now == nil {
		now = time.Now
	}
	return &RecordReadReceiptUseCase{db: db, repo: repo, outbox: outbox, now: now}
}

// Execute records r for the tenant in ctx and says what it did; only a
// failure to read or write the shop's messages is an error.
func (uc *RecordReadReceiptUseCase) Execute(ctx context.Context, r mcDomain.ReadReceipt) (mcDomain.ReceiptOutcome, error) {
	id := messaging.NormalMessageID(r.OriginalMessageID)
	if id == "" {
		return mcDomain.ReceiptUnknownMessage, nil
	}
	outcome := mcDomain.ReceiptUnknownMessage
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		sent, err := uc.repo.FindSent(ctx, id)
		switch {
		case err != nil:
			return err
		case sent == nil:
			return nil
		case !r.IsFrom(sent.Recipient):
			outcome = mcDomain.ReceiptOtherRecipient
			return nil
		case !r.Displayed():
			outcome = mcDomain.ReceiptNotDisplayed
			return nil
		}
		marked, err := uc.repo.MarkRead(ctx, mcDomain.MessageRead{MessageID: id, Sent: *sent, At: uc.readAt(r)})
		if err != nil {
			return err
		}
		if !marked {
			outcome = mcDomain.ReceiptAlreadyRead
			return nil
		}
		outcome = mcDomain.ReceiptMarkedRead
		return eventrecord.Record(ctx, uc.outbox, events.SentEmailRead, sent.ID, eventrecord.Data{"source": string(sent.Source)})
	})
	if err != nil {
		return "", fmt.Errorf("recordReadReceipt: %w", err)
	}
	return outcome, nil
}

// readAt is when the receipt says it was written, unless it says none or
// a time still to come: then when it arrived.
func (uc *RecordReadReceiptUseCase) readAt(r mcDomain.ReadReceipt) time.Time {
	now := uc.now().UTC()
	if r.Date.IsZero() || r.Date.After(now) {
		return now
	}
	return r.Date.UTC()
}

// ReadReceiptSettingsView is the shop's read receipt settings with what
// the screen shows beside them: the address its emails go out from (the
// receipts' default address) and whether email-in reads a mailbox (the
// receipts are only seen when they arrive in it).
type ReadReceiptSettingsView struct {
	Settings      mcDomain.ReadReceiptSettings
	SenderAddress string
	EmailInOn     bool
}

// mailboxReader is the shop's email-in mailbox.
type mailboxReader interface {
	Get(ctx context.Context) (*emailin.Mailbox, error)
}

// readReceiptView reads what ReadReceiptSettingsView shows beside the
// settings.
type readReceiptView struct {
	db      *gorm.DB
	sender  messaging.Client
	mailbox mailboxReader
}

func (v readReceiptView) of(ctx context.Context, s mcDomain.ReadReceiptSettings) (ReadReceiptSettingsView, error) {
	out := ReadReceiptSettingsView{Settings: s}
	connFrom, err := messaging.SenderAddressOf(ctx, v.sender)
	if err != nil {
		return out, err
	}
	out.SenderAddress = messaging.FromAddress(connFrom, messaging.Message{})
	err = tenant.WithTenant(ctx, v.db, func(ctx context.Context) error {
		m, err := v.mailbox.Get(ctx)
		if errors.Is(err, emailin.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		out.EmailInOn = m.Enabled
		return nil
	})
	return out, err
}

type GetReadReceiptSettingsUseCase struct {
	repo mcDomain.ReadReceiptSettingsRepository
	view readReceiptView
}

// NewGetReadReceiptSettingsUseCase reads the settings; sender is the
// shop's email client (it says the address it sends as).
func NewGetReadReceiptSettingsUseCase(db *gorm.DB, repo mcDomain.ReadReceiptSettingsRepository, sender messaging.Client, mailbox mailboxReader) *GetReadReceiptSettingsUseCase {
	return &GetReadReceiptSettingsUseCase{repo: repo, view: readReceiptView{db: db, sender: sender, mailbox: mailbox}}
}

func (uc *GetReadReceiptSettingsUseCase) Execute(ctx context.Context) (ReadReceiptSettingsView, error) {
	var s mcDomain.ReadReceiptSettings
	err := tenant.WithTenant(ctx, uc.view.db, func(ctx context.Context) error {
		var err error
		s, err = uc.repo.Get(ctx)
		return err
	})
	if err != nil {
		return ReadReceiptSettingsView{}, fmt.Errorf("getReadReceiptSettings: %w", err)
	}
	out, err := uc.view.of(ctx, s)
	if err != nil {
		return ReadReceiptSettingsView{}, fmt.Errorf("getReadReceiptSettings: %w", err)
	}
	return out, nil
}

type UpdateReadReceiptSettingsUseCase struct {
	repo   mcDomain.ReadReceiptSettingsRepository
	outbox eventrecord.Enqueuer
	view   readReceiptView
}

func NewUpdateReadReceiptSettingsUseCase(db *gorm.DB, repo mcDomain.ReadReceiptSettingsRepository, outbox eventrecord.Enqueuer,
	sender messaging.Client, mailbox mailboxReader) *UpdateReadReceiptSettingsUseCase {
	return &UpdateReadReceiptSettingsUseCase{repo: repo, outbox: outbox, view: readReceiptView{db: db, sender: sender, mailbox: mailbox}}
}

// Execute sets whether the shop asks for read receipts and where they go.
func (uc *UpdateReadReceiptSettingsUseCase) Execute(ctx context.Context, in mcDomain.ReadReceiptSettings) (ReadReceiptSettingsView, error) {
	in = in.Normalized()
	if err := in.Validate(); err != nil {
		return ReadReceiptSettingsView{}, fmt.Errorf("updateReadReceiptSettings: %w", err)
	}
	err := tenant.WithTenant(ctx, uc.view.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		in.TenantID = tenant.IDFromContext(ctx)
		if err := uc.repo.Save(ctx, in); err != nil {
			return err
		}
		changes := eventrecord.NewChanges().Set("ask", before.Ask, in.Ask).Set("address", before.Address, in.Address)
		if len(changes.Fields()) == 0 {
			return nil
		}
		return eventrecord.Record(ctx, uc.outbox, events.ReadReceiptSettingsUpdated, in.TenantID, changes)
	})
	if err != nil {
		return ReadReceiptSettingsView{}, fmt.Errorf("updateReadReceiptSettings: %w", err)
	}
	out, err := uc.view.of(ctx, in)
	if err != nil {
		return ReadReceiptSettingsView{}, fmt.Errorf("updateReadReceiptSettings: %w", err)
	}
	return out, nil
}
