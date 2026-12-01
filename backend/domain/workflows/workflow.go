// Package workflows is how a shop invoices: an invoice workflow sets the
// payment term and the payment text printed under an invoice, in each
// document language. A shop has one default workflow; a customer or an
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
)

const (
	maxName = 80
	maxText = 1000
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
	// IsDefault: invoices follow it unless their customer or they
	// themselves name another.
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Input is a workflow as typed.
type Input struct {
	Name            string
	PaymentTermDays int
	// NumberFormat "" is StandardNumberFormat.
	NumberFormat string
	PaymentTexts map[string]string
}

// Standard is the workflow of a shop that has none of its own: not
// stored, so it has no ID.
func Standard(tenantID string) Workflow {
	return Workflow{TenantID: tenantID, Name: "Standard", PaymentTermDays: StandardPaymentTermDays, NumberFormat: StandardNumberFormat, IsDefault: true, PaymentTexts: map[string]string{}}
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
	texts := map[string]string{}
	for lang, text := range in.PaymentTexts {
		if !isLanguage(lang) {
			return ErrInvalidLanguage
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > maxText {
			return ErrTextTooLong
		}
		if unknown := Unknown(text); len(unknown) > 0 {
			return fmt.Errorf("%w: {%s}", ErrUnknownPlaceholder, strings.Join(unknown, "}, {"))
		}
		texts[lang] = text
	}
	w.Name, w.PaymentTermDays, w.NumberFormat, w.PaymentTexts, w.UpdatedAt = name, in.PaymentTermDays, format, texts, now
	return nil
}

// PaymentText is the payment text in lang: its own, else the standard one.
func (w Workflow) PaymentText(lang string) string {
	if t := w.PaymentTexts[lang]; t != "" {
		return t
	}
	return StandardPaymentText(lang)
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
