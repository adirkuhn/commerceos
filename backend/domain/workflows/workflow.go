// Package workflows is how a shop invoices: an invoice workflow sets the
// payment term, the payment text printed under an invoice and the payment
// reminders sent when it is late, in each document language. A shop has one default workflow; a customer or an
// invoice may follow another. Without any of its own, a shop invoices by
// the standard workflow (Standard).
package workflows

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

const (
	maxName    = 80
	maxText    = 1000
	maxSubject = 200
	// MaxReminderDays bounds when reminders start and how far apart.
	MaxReminderDays = 365
	// MaxReminders bounds how many reminders a workflow sends by itself.
	MaxReminders = 10
	// MaxPaymentTermDays bounds a workflow's payment term.
	MaxPaymentTermDays = 365
	// StandardPaymentTermDays is the standard workflow's term.
	StandardPaymentTermDays = 14
)

var (
	ErrNotFound           = errs.New("WORKFLOW_NOT_FOUND", "workflow not found")
	ErrNameRequired       = errs.New("WORKFLOW_NAME_REQUIRED", "a workflow needs a name")
	ErrNameTooLong        = errs.New("WORKFLOW_NAME_TOO_LONG", "a workflow's name can be at most 80 characters")
	ErrNameTaken          = errs.New("WORKFLOW_NAME_TAKEN", "another workflow already has this name")
	ErrInvalidPaymentTerm = errs.New("WORKFLOW_INVALID_PAYMENT_TERM", "the payment term is 0 to 365 days")
	ErrInvalidLanguage    = errs.New("WORKFLOW_INVALID_LANGUAGE", "a text is in en, nl or pt-BR")
	ErrTextTooLong        = errs.New("WORKFLOW_TEXT_TOO_LONG", "a text can be at most 1000 characters")
	ErrUnknownPlaceholder = errs.NewWithCause("WORKFLOW_UNKNOWN_PLACEHOLDER", "the text names a value that does not exist")
	ErrInvalidReminders   = errs.New("WORKFLOW_INVALID_REMINDERS", "reminders start 1 to 365 days after the due date, come 1 to 365 days apart, and number 1 to 10")
	ErrSubjectTooLong     = errs.New("WORKFLOW_SUBJECT_TOO_LONG", "a reminder's subject is one line of at most 200 characters")
	ErrDefaultNotDeleted  = errs.New("WORKFLOW_DEFAULT_NOT_DELETED", "the default workflow cannot be deleted; make another one the default first")
)

// Languages are the languages a workflow's texts are written in.
var Languages = []string{"en", "nl", "pt-BR"}

// standardPaymentTexts are the payment texts a workflow prints when it
// has none of its own in a language.
var standardPaymentTexts = map[string]string{
	"en":    "Please pay {amount} by {due_date} to {iban} ({account_holder}), mentioning {payment_reference}.",
	"nl":    "Graag {amount} betalen voor {due_date} op {iban} ({account_holder}), onder vermelding van {payment_reference}.",
	"pt-BR": "Por favor, pague {amount} até {due_date} para {iban} ({account_holder}), mencionando {payment_reference}.",
}

// StandardPaymentText is the payment text of a workflow with none of its
// own in lang; English for an unknown language.
func StandardPaymentText(lang string) string {
	if t, ok := standardPaymentTexts[lang]; ok {
		return t
	}
	return standardPaymentTexts["en"]
}

// standardReminderSubjects and standardReminderBodies are the reminder
// a workflow sends when it has none of its own in a language.
var (
	standardReminderSubjects = map[string]string{
		"en":    "Reminder: invoice {invoice_number} is still open",
		"nl":    "Herinnering: factuur {invoice_number} staat nog open",
		"pt-BR": "Lembrete: a fatura {invoice_number} ainda está em aberto",
	}
	standardReminderBodies = map[string]string{
		"en": "Hello,\n\nInvoice {invoice_number} of {invoice_date} was due on {due_date}, and {unpaid} of it is still open. " +
			"Could you pay it to {iban} ({account_holder}), mentioning {payment_reference}? If you have paid in the meantime, please ignore this message.\n\n" +
			"Kind regards,\n{company}",
		"nl": "Hallo,\n\nFactuur {invoice_number} van {invoice_date} had op {due_date} betaald moeten zijn, en er staat nog {unpaid} open. " +
			"Wil je dit overmaken naar {iban} ({account_holder}) onder vermelding van {payment_reference}? Heb je inmiddels betaald, dan kun je dit bericht negeren.\n\n" +
			"Met vriendelijke groet,\n{company}",
		"pt-BR": "Olá,\n\nA fatura {invoice_number} de {invoice_date} venceu em {due_date}, e ainda há {unpaid} em aberto. " +
			"Poderia pagar para {iban} ({account_holder}), mencionando {payment_reference}? Se já pagou, por favor desconsidere esta mensagem.\n\n" +
			"Atenciosamente,\n{company}",
	}
)

// StandardReminderSubject is the subject of a reminder in lang from a
// workflow with none of its own; English for an unknown language.
func StandardReminderSubject(lang string) string { return inLanguage(standardReminderSubjects, lang) }

// StandardReminderBody is the text of a reminder in lang from a workflow
// with none of its own; English for an unknown language.
func StandardReminderBody(lang string) string { return inLanguage(standardReminderBodies, lang) }

func inLanguage(texts map[string]string, lang string) string {
	if t, ok := texts[lang]; ok {
		return t
	}
	return texts["en"]
}

// standardEmailSubjects and standardEmailBodies are the email an invoice
// is sent with when its workflow has none of its own in a language.
var (
	standardEmailSubjects = map[string]string{
		"en":    "Invoice {invoice_number} from {company}",
		"nl":    "Factuur {invoice_number} van {company}",
		"pt-BR": "Fatura {invoice_number} de {company}",
	}
	standardEmailBodies = map[string]string{
		"en": "Hello,\n\nAttached is invoice {invoice_number} of {invoice_date} for {amount}. " +
			"We'd appreciate payment by {due_date} to {iban}, mentioning {payment_reference}.\n\nKind regards,\n{company}",
		"nl": "Hallo,\n\nIn de bijlage vind je factuur {invoice_number} van {invoice_date} voor {amount}. " +
			"Graag ontvangen we de betaling voor {due_date} op {iban}, onder vermelding van {payment_reference}.\n\nMet vriendelijke groet,\n{company}",
		"pt-BR": "Olá,\n\nSegue em anexo a fatura {invoice_number} de {invoice_date} no valor de {amount}. " +
			"Agradecemos o pagamento até {due_date} para {iban}, mencionando {payment_reference}.\n\nAtenciosamente,\n{company}",
	}
)

// The paid texts: what a workflow prints under, and emails with, an
// invoice that has nothing left to pay, when it has none of its own.
var (
	standardPaidPaymentTexts = map[string]string{
		"en":    "This invoice has already been paid. Thank you!",
		"nl":    "Deze factuur is al betaald. Dank je wel!",
		"pt-BR": "Esta fatura já foi paga. Obrigado!",
	}
	standardPaidEmailSubjects = map[string]string{
		"en":    "Invoice {invoice_number} from {company} (paid)",
		"nl":    "Factuur {invoice_number} van {company} (betaald)",
		"pt-BR": "Fatura {invoice_number} de {company} (paga)",
	}
	standardPaidEmailBodies = map[string]string{
		"en": "Hello,\n\nAttached is invoice {invoice_number} of {invoice_date} for {amount}. " +
			"It has already been paid, so there is nothing left to do. Thank you!\n\nKind regards,\n{company}",
		"nl": "Hallo,\n\nIn de bijlage vind je factuur {invoice_number} van {invoice_date} voor {amount}. " +
			"Deze is al betaald, je hoeft dus niets meer te doen. Dank je wel!\n\nMet vriendelijke groet,\n{company}",
		"pt-BR": "Olá,\n\nSegue em anexo a fatura {invoice_number} de {invoice_date} no valor de {amount}. " +
			"Ela já foi paga, então não há mais nada a fazer. Obrigado!\n\nAtenciosamente,\n{company}",
	}
)

// StandardPaidPaymentText, StandardPaidEmailSubject and
// StandardPaidEmailBody are the paid texts of a workflow with none of its
// own in lang; English for an unknown language.
func StandardPaidPaymentText(lang string) string  { return inLanguage(standardPaidPaymentTexts, lang) }
func StandardPaidEmailSubject(lang string) string { return inLanguage(standardPaidEmailSubjects, lang) }
func StandardPaidEmailBody(lang string) string    { return inLanguage(standardPaidEmailBodies, lang) }

// StandardEmailSubject is the subject an invoice is emailed with in lang
// from a workflow with none of its own; English for an unknown language.
func StandardEmailSubject(lang string) string { return inLanguage(standardEmailSubjects, lang) }

// StandardEmailBody is the message an invoice is emailed with in lang
// from a workflow with none of its own; English for an unknown language.
func StandardEmailBody(lang string) string { return inLanguage(standardEmailBodies, lang) }

// Reminders is whether a workflow reminds late invoices by itself (On),
// and when. Reminders can be sent by hand either way.
type Reminders struct {
	On bool
	invoices.ReminderSchedule
}

// StandardReminders is the schedule of a workflow that names none:
// switched off; when on, a week after the due date, then every two weeks,
// three in all.
var StandardReminders = Reminders{ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 7, RepeatDays: 14, Max: 3}}

func (r Reminders) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	if !in(r.FirstAfterDays, 1, MaxReminderDays) || !in(r.RepeatDays, 1, MaxReminderDays) || !in(r.Max, 1, MaxReminders) {
		return ErrInvalidReminders
	}
	return nil
}

type Workflow struct {
	ID       string
	TenantID string
	Name     string
	// PaymentTermDays is how long its invoices give to pay, unless the
	// customer has a term of their own.
	PaymentTermDays int
	// NumberFormat is how its invoices are numbered.
	NumberFormat NumberFormat
	// PaymentTexts is the text under an invoice asking to pay, by
	// language; a language left out prints the standard text.
	PaymentTexts map[string]string
	// Reminders is when its late invoices are reminded.
	Reminders Reminders
	// ReminderSubjects and ReminderBodies are its reminder's email, by
	// language; a language left out sends the standard one.
	ReminderSubjects map[string]string
	ReminderBodies   map[string]string
	// EmailSubjects and EmailBodies are the email its invoices are sent
	// with, by language; a language left out sends the standard one.
	EmailSubjects map[string]string
	EmailBodies   map[string]string
	// PaidPaymentTexts, PaidEmailSubjects and PaidEmailBodies are the same
	// texts for an invoice with nothing left to pay (PaymentTextFor,
	// EmailFor); a language left out uses the standard paid text.
	PaidPaymentTexts  map[string]string
	PaidEmailSubjects map[string]string
	PaidEmailBodies   map[string]string
	// Quotes is how its quotes are answered online, and
	// QuoteEmailSubjects and QuoteEmailBodies the email they are sent
	// with for that, by language.
	Quotes             QuoteSettings
	QuoteEmailSubjects map[string]string
	QuoteEmailBodies   map[string]string
	// IsDefault: invoices follow it unless their customer or they
	// themselves name another.
	IsDefault bool
	// SenderIdentityID is the sender identity its documents go out as
	// unless they pick their own (domain/senders); nil is the company
	// profile.
	SenderIdentityID *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Input is a workflow as typed.
type Input struct {
	Name            string
	PaymentTermDays int
	// NumberFormat "" is StandardNumberFormat.
	NumberFormat string
	PaymentTexts map[string]string
	// Reminders nil is StandardReminders.
	Reminders        *Reminders
	ReminderSubjects map[string]string
	ReminderBodies   map[string]string
	EmailSubjects    map[string]string
	EmailBodies      map[string]string
	// The texts for paid invoices.
	PaidPaymentTexts  map[string]string
	PaidEmailSubjects map[string]string
	PaidEmailBodies   map[string]string
	// Quotes nil is StandardQuoteSettings.
	Quotes             *QuoteSettings
	QuoteEmailSubjects map[string]string
	QuoteEmailBodies   map[string]string
}

// Standard is the workflow of a shop that has none of its own: not
// stored, so it has no ID.
func Standard(tenantID string) Workflow {
	return Workflow{TenantID: tenantID, Name: "Standard", PaymentTermDays: StandardPaymentTermDays, NumberFormat: StandardNumberFormat, IsDefault: true,
		PaymentTexts: map[string]string{}, Reminders: StandardReminders, ReminderSubjects: map[string]string{}, ReminderBodies: map[string]string{},
		EmailSubjects: map[string]string{}, EmailBodies: map[string]string{},
		PaidPaymentTexts: map[string]string{}, PaidEmailSubjects: map[string]string{}, PaidEmailBodies: map[string]string{},
		Quotes: StandardQuoteSettings, QuoteEmailSubjects: map[string]string{}, QuoteEmailBodies: map[string]string{}}
}

// New is a workflow as typed, checked.
func New(tenantID string, in Input, now time.Time) (*Workflow, error) {
	w := &Workflow{TenantID: tenantID, CreatedAt: now}
	if err := w.Revise(in, now); err != nil {
		return nil, err
	}
	return w, nil
}

// Revise replaces the workflow's settings with in, checked.
func (w *Workflow) Revise(in Input, now time.Time) error {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return ErrNameRequired
	case utf8.RuneCountInString(name) > maxName:
		return ErrNameTooLong
	case in.PaymentTermDays < 0 || in.PaymentTermDays > MaxPaymentTermDays:
		return ErrInvalidPaymentTerm
	}
	format := NumberFormat(strings.TrimSpace(in.NumberFormat))
	if format == "" {
		format = StandardNumberFormat
	}
	if err := format.Check(); err != nil {
		return err
	}
	reminders := StandardReminders
	if in.Reminders != nil {
		reminders = *in.Reminders
	}
	if err := reminders.check(); err != nil {
		return err
	}
	texts, err := cleanTexts(in.PaymentTexts, maxText, ErrTextTooLong, Unknown)
	if err != nil {
		return err
	}
	subjects, err := cleanSubjects(in.ReminderSubjects, UnknownReminder)
	if err != nil {
		return err
	}
	bodies, err := cleanTexts(in.ReminderBodies, maxText, ErrTextTooLong, UnknownReminder)
	if err != nil {
		return err
	}
	emailSubjects, err := cleanSubjects(in.EmailSubjects, Unknown)
	if err != nil {
		return err
	}
	emailBodies, err := cleanTexts(in.EmailBodies, maxText, ErrTextTooLong, Unknown)
	if err != nil {
		return err
	}
	paidTexts, err := cleanTexts(in.PaidPaymentTexts, maxText, ErrTextTooLong, Unknown)
	if err != nil {
		return err
	}
	paidSubjects, err := cleanSubjects(in.PaidEmailSubjects, Unknown)
	if err != nil {
		return err
	}
	paidBodies, err := cleanTexts(in.PaidEmailBodies, maxText, ErrTextTooLong, Unknown)
	if err != nil {
		return err
	}
	quoteSettings := StandardQuoteSettings
	if in.Quotes != nil {
		quoteSettings = *in.Quotes
	}
	if quoteSettings, err = quoteSettings.check(); err != nil {
		return err
	}
	quoteSubjects, err := cleanSubjects(in.QuoteEmailSubjects, UnknownQuote)
	if err != nil {
		return err
	}
	quoteBodies, err := cleanTexts(in.QuoteEmailBodies, maxText, ErrTextTooLong, UnknownQuote)
	if err != nil {
		return err
	}
	w.Quotes, w.QuoteEmailSubjects, w.QuoteEmailBodies = quoteSettings, quoteSubjects, quoteBodies
	w.Name, w.PaymentTermDays, w.NumberFormat, w.PaymentTexts, w.UpdatedAt = name, in.PaymentTermDays, format, texts, now
	w.Reminders, w.ReminderSubjects, w.ReminderBodies = reminders, subjects, bodies
	w.EmailSubjects, w.EmailBodies = emailSubjects, emailBodies
	w.PaidPaymentTexts, w.PaidEmailSubjects, w.PaidEmailBodies = paidTexts, paidSubjects, paidBodies
	return nil
}

// cleanSubjects is cleanTexts for an email's subject: one line, at most
// maxSubject characters.
func cleanSubjects(texts map[string]string, unknown func(string) []string) (map[string]string, error) {
	out, err := cleanTexts(texts, maxSubject, ErrSubjectTooLong, unknown)
	if err != nil {
		return nil, err
	}
	for _, s := range out {
		if strings.ContainsAny(s, "\r\n") {
			return nil, ErrSubjectTooLong
		}
	}
	return out, nil
}

// cleanTexts is texts by language trimmed, empty ones left out, each
// checked for its length (at most max, else tooLong) and its names in
// braces (unknown lists those that are no placeholder).
func cleanTexts(texts map[string]string, max int, tooLong error, unknown func(string) []string) (map[string]string, error) {
	out := map[string]string{}
	for lang, text := range texts {
		if !isLanguage(lang) {
			return nil, ErrInvalidLanguage
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > max {
			return nil, tooLong
		}
		if names := unknown(text); len(names) > 0 {
			return nil, fmt.Errorf("%w: {%s}", ErrUnknownPlaceholder, strings.Join(names, "}, {"))
		}
		out[lang] = text
	}
	return out, nil
}

// SetPaymentText replaces its payment text in lang alone, checked like
// Revise does. An empty text, or the standard one, leaves the language to
// follow the standard text.
func (w *Workflow) SetPaymentText(lang, text string, now time.Time) error {
	text = strings.TrimSpace(text)
	if text == StandardPaymentText(lang) {
		text = ""
	}
	cleaned, err := cleanTexts(map[string]string{lang: text}, maxText, ErrTextTooLong, Unknown)
	if err != nil {
		return err
	}
	texts := make(map[string]string, len(w.PaymentTexts)+1)
	for l, t := range w.PaymentTexts {
		if l != lang {
			texts[l] = t
		}
	}
	if t, ok := cleaned[lang]; ok {
		texts[lang] = t
	}
	w.PaymentTexts, w.UpdatedAt = texts, now
	return nil
}

// PaymentText is the payment text in lang: its own, else the standard one.
func (w Workflow) PaymentText(lang string) string {
	if t := w.PaymentTexts[lang]; t != "" {
		return t
	}
	return StandardPaymentText(lang)
}

// ReminderSubject is the subject of its reminder in lang: its own, else
// the standard one.
func (w Workflow) ReminderSubject(lang string) string {
	if t := w.ReminderSubjects[lang]; t != "" {
		return t
	}
	return StandardReminderSubject(lang)
}

// ReminderBody is the text of its reminder in lang: its own, else the
// standard one.
func (w Workflow) ReminderBody(lang string) string {
	if t := w.ReminderBodies[lang]; t != "" {
		return t
	}
	return StandardReminderBody(lang)
}

// EmailSubject is the subject its invoices are emailed with in lang: its
// own, else the standard one.
func (w Workflow) EmailSubject(lang string) string {
	if t := w.EmailSubjects[lang]; t != "" {
		return t
	}
	return StandardEmailSubject(lang)
}

// EmailBody is the message its invoices are emailed with in lang: its
// own, else the standard one.
func (w Workflow) EmailBody(lang string) string {
	if t := w.EmailBodies[lang]; t != "" {
		return t
	}
	return StandardEmailBody(lang)
}

// PaymentTextFor is the payment text printed under an invoice in lang:
// the paid one when nothing is left to pay, else the one asking to pay.
func (w Workflow) PaymentTextFor(lang string, paid bool) string {
	if !paid {
		return w.PaymentText(lang)
	}
	return ownElse(w.PaidPaymentTexts, lang, StandardPaidPaymentText)
}

// EmailFor is the subject and message an invoice is emailed with in
// lang: the paid ones when nothing is left to pay. Every way an invoice
// is emailed picks its texts here.
func (w Workflow) EmailFor(lang string, paid bool) (subject, body string) {
	if !paid {
		return w.EmailSubject(lang), w.EmailBody(lang)
	}
	return ownElse(w.PaidEmailSubjects, lang, StandardPaidEmailSubject), ownElse(w.PaidEmailBodies, lang, StandardPaidEmailBody)
}

func ownElse(own map[string]string, lang string, standard func(string) string) string {
	if t := own[lang]; t != "" {
		return t
	}
	return standard(lang)
}

func isLanguage(lang string) bool {
	for _, l := range Languages {
		if l == lang {
			return true
		}
	}
	return false
}

// For is the workflow a document follows: the one chosen (an invoice's,
// else its customer's), else the shop's default, else Standard.
func For(all []Workflow, tenantID string, chosen ...*string) Workflow {
	for _, id := range chosen {
		if id == nil {
			continue
		}
		for _, w := range all {
			if w.ID == *id {
				return w
			}
		}
	}
	for _, w := range all {
		if w.IsDefault {
			return w
		}
	}
	return Standard(tenantID)
}

// Repository stores a shop's workflows. List is by name; Create assigns
// ID; SetDefault makes id the only default.
type Repository interface {
	List(ctx context.Context) ([]Workflow, error)
	Get(ctx context.Context, id string) (*Workflow, error)
	Create(ctx context.Context, w *Workflow) error
	Update(ctx context.Context, w *Workflow) error
	Delete(ctx context.Context, id string) error
	SetDefault(ctx context.Context, id string) error
}

// OwnEmailFor is the workflow's own email for its invoices in lang (paid
// or not) when it has written one, ok false otherwise: the Message
// Center's template goes then (#409). A half it did not write (only the
// subject, only the message) is the standard one, as before.
func (w Workflow) OwnEmailFor(lang string, paid bool) (subject, body string, ok bool) {
	subjects, bodies := w.EmailSubjects, w.EmailBodies
	if paid {
		subjects, bodies = w.PaidEmailSubjects, w.PaidEmailBodies
	}
	if subjects[lang] == "" && bodies[lang] == "" {
		return "", "", false
	}
	subject, body = w.EmailFor(lang, paid)
	return subject, body, true
}

// OwnReminderFor is the workflow's own reminder in lang when it has
// written one, ok false otherwise (see OwnEmailFor).
func (w Workflow) OwnReminderFor(lang string) (subject, body string, ok bool) {
	if w.ReminderSubjects[lang] == "" && w.ReminderBodies[lang] == "" {
		return "", "", false
	}
	return w.ReminderSubject(lang), w.ReminderBody(lang), true
}
