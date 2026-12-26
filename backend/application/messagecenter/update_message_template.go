package messagecenter

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type UpdateMessageTemplateInput struct {
	ID       string
	Name     string
	Category mcDomain.Category
	Channels []messaging.Channel
	Subject  string
	Body     string
	TextBody string
	// Design replaces the visual editor's project JSON when set; nil keeps
	// it (the simple template form never sends it) unless Body changed.
	Design  *[]byte
	Enabled bool
	// TextLanguage is the language Subject, Body and TextBody are in; ""
	// keeps the template's.
	TextLanguage locale.Locale
	// Translations replace the template's words in the other languages
	// when set (a language left out is missing); nil keeps them.
	Translations *map[locale.Locale]TranslationInput
}

type UpdateMessageTemplateUseCase struct {
	db     *gorm.DB
	repo   mcDomain.MessageTemplateRepository
	outbox eventrecord.Enqueuer
}

func NewUpdateMessageTemplateUseCase(db *gorm.DB, repo mcDomain.MessageTemplateRepository, outbox eventrecord.Enqueuer) *UpdateMessageTemplateUseCase {
	return &UpdateMessageTemplateUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *UpdateMessageTemplateUseCase) Execute(ctx context.Context, in UpdateMessageTemplateInput) (*mcDomain.MessageTemplate, error) {
	if err := validateMessageTemplateInput(in.Name, in.Category, in.Channels, in.Body, in.TextBody); err != nil {
		return nil, fmt.Errorf("updateMessageTemplate: %w", err)
	}

	var tmpl mcDomain.MessageTemplate
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.repo.FindByID(ctx, in.ID)
		if err != nil {
			return err
		}
		before := *existing
		// A template saved before languages keeps "" (the shop's) until
		// it is told its language.
		own := existing.TextLanguage
		if in.TextLanguage != "" {
			if own, err = ownLanguage(in.TextLanguage, "", ""); err != nil {
				return err
			}
		}
		if in.Translations != nil {
			if existing.Translations, err = translationsOf(own, in.Channels, *in.Translations, before.Translations); err != nil {
				return err
			}
		}
		existing.TextLanguage = own
		existing.Name = in.Name
		existing.Category = in.Category
		existing.Channels = in.Channels
		existing.Subject = in.Subject
		existing.Body = in.Body
		existing.TextBody = in.TextBody
		switch {
		case in.Design != nil:
			existing.Design = *in.Design
		case in.Body != before.Body:
			// The body was edited by hand: the stored design no longer
			// matches it, so the visual editor reopens from the new body.
			existing.Design = nil
		}
		existing.Enabled = in.Enabled
		existing.UpdatedAt = time.Now()
		if err := uc.repo.Update(ctx, existing); err != nil {
			return err
		}
		tmpl = *existing
		return eventrecord.Record(ctx, uc.outbox, events.MessageTemplateUpdated, tmpl.ID, eventrecord.NewChanges().
			Set("name", before.Name, tmpl.Name).
			Set("category", string(before.Category), string(tmpl.Category)).
			Set("channels", before.Channels, tmpl.Channels).
			Set("subject", before.Subject, tmpl.Subject).
			Set("body", before.Body, tmpl.Body).
			Set("text_body", before.TextBody, tmpl.TextBody).
			Set("has_design", len(before.Design) > 0, len(tmpl.Design) > 0).
			Set("text_language", string(before.TextLanguage), string(tmpl.TextLanguage)).
			Set("languages", languagesWithWords(before), languagesWithWords(tmpl)).
			Set("translations", translationsDigest(before.Translations), translationsDigest(tmpl.Translations)).
			Set("enabled", before.Enabled, tmpl.Enabled))
	})
	if err != nil {
		return nil, fmt.Errorf("updateMessageTemplate: %w", err)
	}
	return &tmpl, nil
}
