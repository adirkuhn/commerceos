package messagecenter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"

	"github.com/adirkuhn/commerceos/application/tenantemail"
	"slices"
	"strings"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// connectionLister is integrations.ConnectionRepository narrowed to point
// of use -- finds the tenant's WhatsApp/Email connections, same narrowing
// application/whatsapp's own use cases already do.
type connectionLister interface {
	ListByTenant(ctx context.Context) ([]integrationsDomain.Connection, error)
}

// pendingSend is one resolved (channel, recipient, rendered content) tuple,
// gathered while the DB transaction is open and actually sent afterwards --
// a "read inside the transaction, send after it closes" split, so a slow
// network call to an email/WhatsApp provider never holds a DB transaction
// open.
type pendingSend struct {
	channel messaging.Channel
	to      string
	subject string
	body    string
	// rule and template the send came from, the order it is about and
	// the customer it is for (empty when none), for the history.
	ruleID, templateID       string
	salesOrderID, customerID string
	// toCustomer: it goes to the customer the message is about (not to
	// staff or a rule's extra recipient).
	toCustomer bool
	// language the message is written in.
	language locale.Locale
	// attachments go with an email (WithDocuments).
	attachments []messaging.Attachment
}

// dedupeKey is one send of one event's rule: the same event redelivered
// gives the same key, so it finds the message saved the first time and
// does not send it again. No event id gives none.
func (s pendingSend) dedupeKey(eventID string) string {
	if eventID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{eventID, s.ruleID, string(s.channel), strings.ToLower(s.to)}, "\x00")))
	return "automation:" + hex.EncodeToString(sum[:])
}

// messageKey is what tells an event's messages apart: its id, or -- for a
// trigger whose events name the message they ask for
// (mcDomain.Trigger.MessageKeyField) -- that name, so the same message
// asked for twice is sent once.
func messageKey(trigger mcDomain.Trigger, eventID string, data map[string]any) string {
	if trigger.MessageKeyField == "" {
		return eventID
	}
	if k, _ := data[trigger.MessageKeyField].(string); strings.TrimSpace(k) != "" {
		return trigger.Subject + ":" + k
	}
	return eventID
}

// skipKey is an event's rule recorded as skipped, once.
func skipKey(eventID, ruleID string) string {
	if eventID == "" {
		return ""
	}
	return "automation-skip:" + eventID + ":" + ruleID
}

// EvaluateAutomationRulesUseCase is what every automation-engine consumer
// (infrastructure/consumers.AutomationEngineConsumer, one per trigger
// subject) calls on each received event: find every enabled AutomationRule
// for this subject, keep the ones whose Conditions match the event's own
// payload, and send each matched rule's MessageTemplate.
//
// Who it goes to is the trigger's audience (mcDomain.AudienceFor: the
// order's customer, or for staff triggers the notification recipients of a
// category), resolved by one audienceResolver per audience kind, plus the
// rule's ExtraRecipients on the email channel. A trigger whose audience
// resolves to nobody still sends to those extra recipients.
type EvaluateAutomationRulesUseCase struct {
	db                 *gorm.DB
	ruleRepo           mcDomain.AutomationRuleRepository
	templateRepo       mcDomain.MessageTemplateRepository
	audiences          map[mcDomain.AudienceKind]audienceResolver
	orders             OrderSources
	store              StoreSources
	connRepo           connectionLister
	evolutionFactory   integrationsDomain.EvolutionAPIClientFactory
	encryptionSecret   string
	emailClientFactory messaging.EmailClientFactory
	// history saves automation messages in the tenant's sent-message
	// history before they go (and skips, and why); nil saves nothing.
	history sentHistory
	// receipts gives every email its Message-ID and asks the customer's
	// for a read receipt; nil gives the Message-ID only.
	receipts *ReadReceiptStamper
	// suppressors keep a trigger's customer messages from going when
	// another message told the customer already (see WithSuppressor).
	suppressors map[string]messageSuppressor
	// tracking says which orders' sales channels tell the customer about
	// the parcel themselves (#343); nil: Bol and WooCommerce do.
	tracking trackingSettingsReader
	// documents give a trigger's messages their documents (#342: a
	// refund's credit note; see WithDocuments).
	documents map[string]documentSource
	// fallbackEmailClient is used when the tenant has no connected
	// domain/integrations.ProviderEmail integration -- the platform-level
	// SMTP client (or noop) cmd/scheduler/main.go already builds from
	// SMTP_HOST/etc env vars, same fallback every automation email used
	// before per-tenant email connections existed.
	fallbackEmailClient messaging.Client
}

func NewEvaluateAutomationRulesUseCase(
	db *gorm.DB, ruleRepo mcDomain.AutomationRuleRepository, templateRepo mcDomain.MessageTemplateRepository,
	orders OrderSources, store StoreSources, connRepo connectionLister,
	evolutionFactory integrationsDomain.EvolutionAPIClientFactory, encryptionSecret string,
	emailClientFactory messaging.EmailClientFactory, fallbackEmailClient messaging.Client,
	staffRecipients categoryEmailRecipients,
) *EvaluateAutomationRulesUseCase {
	return &EvaluateAutomationRulesUseCase{
		db: db, ruleRepo: ruleRepo, templateRepo: templateRepo,
		audiences: map[mcDomain.AudienceKind]audienceResolver{
			mcDomain.AudienceCustomer: customerAudience{},
			mcDomain.AudienceStaff:    staffAudience{recipients: staffRecipients},
		},
		orders: orders, store: store,
		connRepo:         connRepo,
		evolutionFactory: evolutionFactory, encryptionSecret: encryptionSecret,
		emailClientFactory: emailClientFactory, fallbackEmailClient: fallbackEmailClient,
	}
}

// WithEmailHistory makes the engine record its emails in the tenant's
// sent-email history.
func (uc *EvaluateAutomationRulesUseCase) WithEmailHistory(history sentHistory) *EvaluateAutomationRulesUseCase {
	uc.history = history
	return uc
}

// WithReadReceipts makes the engine ask for read receipts on emails to
// the customer, as the shop's settings say.
func (uc *EvaluateAutomationRulesUseCase) WithReadReceipts(stamper *ReadReceiptStamper) *EvaluateAutomationRulesUseCase {
	uc.receipts = stamper
	return uc
}

type trackingSettingsReader interface {
	Get(ctx context.Context) (mcDomain.TrackingSettings, error)
}

// WithTrackingSettings has the shop's TrackingSettings decide whether an
// order's sales channel tells the customer about the parcel itself
// (channel_tells_customer, #343).
func (uc *EvaluateAutomationRulesUseCase) WithTrackingSettings(s trackingSettingsReader) *EvaluateAutomationRulesUseCase {
	uc.tracking = s
	return uc
}

// messageSuppressor reports whether an event's messages need not go
// because the customer was told already -- in the engine's transaction.
type messageSuppressor interface {
	Suppressed(ctx context.Context, payload map[string]any) (bool, error)
}

// WithSuppressor keeps subject's messages from going when s says the
// customer was told already: each matching rule is recorded as skipped
// (mcDomain.SkipToldAlready).
func (uc *EvaluateAutomationRulesUseCase) WithSuppressor(subject string, s messageSuppressor) *EvaluateAutomationRulesUseCase {
	if uc.suppressors == nil {
		uc.suppressors = map[string]messageSuppressor{}
	}
	uc.suppressors[subject] = s
	return uc
}

func (uc *EvaluateAutomationRulesUseCase) Execute(ctx context.Context, subject, eventID string, payload map[string]any) error {
	var sends []pendingSend
	var skipped []mcDomain.SentEmail
	var conns []integrationsDomain.Connection
	key := eventID

	docs, payload, err := uc.documentsFor(ctx, subject, payload)
	if err != nil {
		return fmt.Errorf("evaluateAutomationRules: documents: %w", err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		rules, err := uc.ruleRepo.ListActiveBySubject(ctx, subject)
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			return nil
		}

		trigger, ok := mcDomain.TriggerFor(subject)
		if !ok {
			return fmt.Errorf("unknown trigger %q", subject)
		}
		data, message, err := uc.messageData(ctx, trigger, payload)
		if err != nil {
			return err
		}
		order, want := message.order, message.language()
		texts := &languageTexts{uc: uc, m: message, byLang: map[locale.Locale]map[string]any{message.shop(): data}}
		resolver, ok := uc.audiences[trigger.Audience.Kind]
		if !ok {
			return fmt.Errorf("no audience resolver for %q", trigger.Audience.Kind)
		}
		aud, err := resolver.resolve(ctx, trigger.Audience, order)
		if err != nil {
			return err
		}

		orderID, customerID := links(trigger.Audience.Kind, order)
		key = messageKey(trigger, eventID, data)
		suppressed := false
		if s, ok := uc.suppressors[subject]; ok {
			if suppressed, err = s.Suppressed(ctx, payload); err != nil {
				return err
			}
		}
		conns, err = uc.connRepo.ListByTenant(ctx)
		if err != nil {
			return err
		}
		whatsappConnected := findWhatsAppConnection(conns) != nil

		for _, rule := range rules {
			if !rule.Matches(data) {
				continue
			}
			template, err := uc.templateRepo.FindByID(ctx, rule.TemplateID)
			if err != nil {
				return err
			}
			channels := template.Channels
			if rule.ChannelOverride != nil {
				channels = []messaging.Channel{*rule.ChannelOverride}
			}
			skip := func(reason string) error {
				subjectLine, _, used, err := texts.written(ctx, template, want, messaging.ChannelEmail)
				if err != nil {
					return err
				}
				skipped = append(skipped, mcDomain.SentEmail{
					Source: mcDomain.SentEmailSourceAutomation, Channel: messaging.ChannelEmail, Subject: subjectLine,
					Status: mcDomain.SentEmailSkipped, Reason: reason, RuleID: rule.ID, TemplateID: template.ID, TriggerSubject: subject,
					SalesOrderID: orderID, CustomerID: customerID, DedupeKey: skipKey(key, rule.ID), Language: used,
				})
				return nil
			}
			if suppressed {
				if err := skip(mcDomain.SkipToldAlready); err != nil {
					return err
				}
				continue
			}
			if !template.Enabled {
				if slices.Contains(channels, messaging.ChannelEmail) {
					if err := skip(mcDomain.SkipTemplateDisabled); err != nil {
						return err
					}
				}
				continue
			}
			recipients, choseWhatsApp := aud.recipients, false
			if trigger.Tracking {
				recipients, choseWhatsApp = tracked(aud.recipients, whatsappConnected, slices.Contains(channels, messaging.ChannelWhatsApp))
			}
			for _, ch := range channels {
				if ch == messaging.ChannelWhatsApp && !whatsappConnected {
					continue
				}
				addresses := channelAddresses(ch, recipients, rule.ExtraRecipients)
				if len(addresses) == 0 {
					if ch == messaging.ChannelEmail {
						reason := mcDomain.SkipNoRecipient
						if choseWhatsApp {
							reason = mcDomain.SkipChoseWhatsApp
						}
						if err := skip(reason); err != nil {
							return err
						}
					}
					continue
				}
				// Extra recipients get the customer's words too.
				subjectLine, body, used, err := texts.written(ctx, template, want, ch)
				if err != nil {
					return err
				}
				var attachments []messaging.Attachment
				if ch == messaging.ChannelEmail {
					attachments = docs.Attachments
				}
				for _, to := range addresses {
					sends = append(sends, pendingSend{channel: ch, to: to, subject: subjectLine, body: body, ruleID: rule.ID, templateID: template.ID,
						salesOrderID: orderID, customerID: customerID, language: used, attachments: attachments,
						toCustomer: trigger.Audience.Kind == mcDomain.AudienceCustomer && audienceAddress(ch, recipients, to)})
				}
			}
		}
		if len(sends) == 0 {
			log.Printf("evaluateAutomationRules: subject %s event %s matched rules but resolved no recipient, skipping send", subject, eventID)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("evaluateAutomationRules: %w", err)
	}

	for _, e := range skipped {
		recordBestEffort(ctx, uc.history, e)
	}
	return uc.dispatch(ctx, subject, key, sends, conns)
}

// links are the order a trigger's messages are about and -- for a
// customer's message -- the customer they go to.
func links(kind mcDomain.AudienceKind, order *loadedOrder) (orderID, customerID string) {
	if order == nil || order.order == nil {
		return "", ""
	}
	orderID = order.order.ID
	if kind != mcDomain.AudienceCustomer {
		return orderID, ""
	}
	switch {
	case order.customer != nil:
		customerID = order.customer.ID
	case order.order.CustomerID != nil:
		customerID = *order.order.CustomerID
	}
	return orderID, customerID
}

// messageData is everything a template and a rule's conditions see: the
// event's payload (an EntityAction's data fields lifted to the top), the
// store's details, and -- for a trigger with a sales order -- the order's
// (see domain/messagecenter.Trigger.Variables). order is nil when the
// trigger has none.
//
// The data is in the shop's language: what a rule's conditions match. A
// message to a customer is then written in their language (see
// loadedMessage.language and languageTexts).
func (uc *EvaluateAutomationRulesUseCase) messageData(ctx context.Context, trigger mcDomain.Trigger, payload map[string]any) (map[string]any, *loadedMessage, error) {
	m, err := uc.loadMessage(ctx, trigger, payload)
	if err != nil {
		return nil, nil, err
	}
	data, err := uc.dataIn(ctx, m, m.shop())
	if err != nil {
		return nil, nil, err
	}
	return data, m, nil
}

func (uc *EvaluateAutomationRulesUseCase) loadMessage(ctx context.Context, trigger mcDomain.Trigger, payload map[string]any) (*loadedMessage, error) {
	settings, err := uc.store.Settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := uc.store.CompanyProfile.Get(ctx)
	if err != nil {
		return nil, err
	}
	m := &loadedMessage{trigger: trigger, payload: payload, profile: profile, settings: settings}
	if uc.tracking != nil {
		if m.tracking, err = uc.tracking.Get(ctx); err != nil {
			return nil, err
		}
	}
	// The ids may be an EntityAction's data fields (templateData lifts them).
	fields := templateData(payload)
	if id, _ := fields[trigger.OrderIDField].(string); trigger.OrderIDField != "" && id != "" {
		shipmentID, _ := fields[trigger.ShipmentIDField].(string)
		if m.order, err = uc.orders.load(ctx, id, shipmentID); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// written is a template's message on ch in want, with the data it is
// rendered with: the whole message in one language (TextFor).
func (t *languageTexts) written(ctx context.Context, template *mcDomain.MessageTemplate, want locale.Locale, ch messaging.Channel) (subject, body string, used locale.Locale, err error) {
	text, used := template.TextFor(want, t.m.shop(), ch)
	data, err := t.data(ctx, used)
	if err != nil {
		return "", "", "", err
	}
	return renderSubject(text.Subject, data), renderBody(text.BodyFor(ch), data, ch), used, nil
}

func merge(into, from map[string]any) {
	for k, v := range from {
		into[k] = v
	}
}

// channelAddresses is every distinct address one channel's message goes
// to: the audience's, then -- email only -- the rule's extra recipients.
// Duplicates (case-insensitive) are sent once.
func channelAddresses(ch messaging.Channel, recipients []recipient, extras []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(addr string) {
		key := strings.ToLower(addr)
		if addr == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, addr)
	}
	for _, r := range recipients {
		add(r.address(ch))
	}
	if ch == messaging.ChannelEmail {
		for _, e := range extras {
			add(e)
		}
	}
	return out
}

// audienceAddress reports addr is one of the audience's own (not a
// rule's extra recipient).
func audienceAddress(ch messaging.Channel, recipients []recipient, addr string) bool {
	for _, r := range recipients {
		if strings.EqualFold(r.address(ch), addr) {
			return true
		}
	}
	return false
}

// dispatch sends every gathered pendingSend, outside the DB transaction
// Execute opened above. Each message is saved before it goes (see
// RecordSentEmailUseCase.Keep) and keyed by the event, so a redelivered
// event never sends a message twice: one that went, or was cut off
// halfway (unknown), is left as it is. A send that failed fails the
// event once every message was tried, so it is redelivered and only the
// failed ones are tried again -- the same retry every other consumer
// here makes; a message that could not be saved was not sent and is
// retried the same way.
func (uc *EvaluateAutomationRulesUseCase) dispatch(ctx context.Context, subject, eventID string, sends []pendingSend, conns []integrationsDomain.Connection) error {
	c := &automationClients{uc: uc, conns: conns}
	var first error
	for _, s := range sends {
		msg := c.prepare(ctx, s)
		send := func(ctx context.Context) error { return c.send(ctx, s, msg) }
		var err error
		if uc.history == nil {
			err = send(ctx)
		} else {
			kept := keptAutomation(subject, eventID, s)
			kept.MessageID = msg.MessageID
			err = uc.history.Keep(ctx, kept, send)
		}
		switch {
		case err == nil, errors.Is(err, mcDomain.ErrSentEmailDuplicate):
			// Sent now, or handled the first time.
		case first == nil:
			first = fmt.Errorf("evaluateAutomationRules: send %s: %w", s.channel, err)
		default:
			log.Printf("evaluateAutomationRules: subject %s event %s: %s for rule %s: %v", subject, eventID, s.channel, s.ruleID, err)
		}
	}
	return first
}

// keptAutomation is how an automation message is saved: its exact words
// (a WhatsApp text kept readable as HTML), what sent it and what it is
// about.
func keptAutomation(subject, eventID string, s pendingSend) mcDomain.SentEmail {
	e := mcDomain.SentEmail{
		Source: mcDomain.SentEmailSourceAutomation, Channel: s.channel, Recipient: s.to, Subject: s.subject, HTMLBody: s.body,
		RuleID: s.ruleID, TemplateID: s.templateID, TriggerSubject: subject, SalesOrderID: s.salesOrderID, CustomerID: s.customerID,
		DedupeKey: s.dedupeKey(eventID), Language: s.language,
	}
	if s.channel != messaging.ChannelEmail {
		e.Subject, e.HTMLBody = "", mcDomain.TextBody(s.body)
	}
	return e
}

// automationClients builds each channel's client once, on its first
// message.
type automationClients struct {
	uc       *EvaluateAutomationRulesUseCase
	conns    []integrationsDomain.Connection
	email    messaging.Client
	whatsapp integrationsDomain.EvolutionAPIClient
}

// emailClient is the tenant's email client, resolved once.
func (c *automationClients) emailClient() (messaging.Client, error) {
	if c.email == nil {
		client, err := c.uc.resolveEmailClient(c.conns)
		if err != nil {
			return nil, err
		}
		c.email = client
	}
	return c.email, nil
}

// prepare is an email send's message, with its Message-ID and -- to the
// customer -- the read receipt request, ready to be saved and sent. A
// client that cannot be resolved still gives a Message-ID; sending
// then fails as before. Other channels have none.
func (c *automationClients) prepare(ctx context.Context, s pendingSend) messaging.Message {
	if s.channel != messaging.ChannelEmail {
		return messaging.Message{}
	}
	// smtp.Client.Send only reads HTMLBody, never Body (see
	// infrastructure/messaging/smtp.Client.Send) -- Body alone here
	// would silently send an empty message.
	msg := messaging.Message{Channel: messaging.ChannelEmail, To: s.to, Subject: s.subject, HTMLBody: s.body, Attachments: s.attachments}
	client, _ := c.emailClient()
	return c.uc.receipts.Stamp(ctx, client, mcDomain.SentEmailSourceAutomation, s.toCustomer, msg)
}

func (c *automationClients) send(ctx context.Context, s pendingSend, msg messaging.Message) error {
	switch s.channel {
	case messaging.ChannelEmail:
		client, err := c.emailClient()
		if err != nil {
			return err
		}
		return client.Send(ctx, msg)
	case messaging.ChannelWhatsApp:
		if c.whatsapp == nil {
			conn := findWhatsAppConnection(c.conns)
			if conn == nil {
				return errors.New("no WhatsApp connection")
			}
			client, err := buildEvolutionClient(c.uc.evolutionFactory, c.uc.encryptionSecret, *conn)
			if err != nil {
				return err
			}
			c.whatsapp = client
		}
		return c.whatsapp.SendText(ctx, s.to, s.body)
	}
	return fmt.Errorf("no sender for channel %q", s.channel)
}

// resolveEmailClient prefers the tenant's own connected email integration
// (domain/integrations.ProviderEmail -- see that constant's doc comment for
// the Connection field mapping) over fallbackEmailClient, the injected
// platform-level SMTP client every automation email used before per-tenant
// email connections existed.
func (uc *EvaluateAutomationRulesUseCase) resolveEmailClient(conns []integrationsDomain.Connection) (messaging.Client, error) {
	return tenantemail.Resolve(conns, uc.encryptionSecret, uc.emailClientFactory, uc.fallbackEmailClient)
}
