package messagecenter

import (
	"context"
	"fmt"
	"html"
	"strings"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// DocumentEmail is a document email ready to go (#409): subject, HTML in
// the shop's look and its plain-text version, and the language its words
// are in.
type DocumentEmail struct {
	Subject  string
	HTML     string
	Text     string
	Language locale.Locale
}

// ComposeDocumentEmailUseCase writes the emails CommerceOS sends with a
// document (an invoice, a credit note, a reminder) from the shop's Message
// Center template, or the built-in one when it has none, the way every
// other email is written: the shop's details and look, values escaped in
// the HTML. It sends nothing; the document's send does.
type ComposeDocumentEmailUseCase struct {
	db        *gorm.DB
	templates mcDomain.MessageTemplateRepository
	profile   companyProfileReader
	settings  tenantSettingsGetter
	look      emailLookReader
}

func NewComposeDocumentEmailUseCase(db *gorm.DB, templates mcDomain.MessageTemplateRepository, profile companyProfileReader,
	settings tenantSettingsGetter) *ComposeDocumentEmailUseCase {
	return &ComposeDocumentEmailUseCase{db: db, templates: templates, profile: profile, settings: settings}
}

// WithEmailLook writes with the shop's own colour and logo (#387).
func (uc *ComposeDocumentEmailUseCase) WithEmailLook(l emailLookReader) *ComposeDocumentEmailUseCase {
	uc.look = l
	return uc
}

// Template is document email key (mcDomain.DefaultInvoiceDue, ...) in
// lang, with values -- the document's -- over the shop's details.
func (uc *ComposeDocumentEmailUseCase) Template(ctx context.Context, key string, lang locale.Locale, values map[string]any) (*DocumentEmail, error) {
	if !mcDomain.IsDocumentEmail(key) {
		return nil, fmt.Errorf("composeDocumentEmail: %s: %w", key, mcDomain.ErrTemplateNotFound)
	}
	shop, err := uc.shopLanguage(ctx)
	if err != nil {
		return nil, fmt.Errorf("composeDocumentEmail: %w", err)
	}
	var (
		text mcDomain.TemplateText
		used locale.Locale
		data map[string]any
	)
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		own, err := uc.shopTemplate(ctx, key)
		if err != nil {
			return err
		}
		if own != nil {
			text, used = own.TextFor(lang, shop, messaging.ChannelEmail)
		} else {
			builtIn, _ := mcDomain.DefaultTemplateFor(key, lang)
			text, used = builtIn.Template.Text(), builtIn.Template.TextLanguage
		}
		data, err = uc.data(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("composeDocumentEmail: %w", err)
	}
	merge(data, values)
	tmpl := mcDomain.MessageTemplate{Body: text.Body, TextBody: text.TextBody}
	return &DocumentEmail{
		Subject:  strings.TrimSpace(renderSubject(text.Subject, data)),
		HTML:     renderBody(tmpl.BodyFor(messaging.ChannelEmail), data, messaging.ChannelEmail),
		Text:     strings.TrimSpace(renderBody(tmpl.BodyFor(messaging.ChannelWhatsApp), data, messaging.ChannelWhatsApp)),
		Language: used,
	}, nil
}

// Written is a message written as plain text -- a workflow's own text or
// one changed when sending, its values already in -- in the shop's frame,
// as written: braces in it are never read as variables.
func (uc *ComposeDocumentEmailUseCase) Written(ctx context.Context, subject, message string) (*DocumentEmail, error) {
	var data map[string]any
	if err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		data, err = uc.data(ctx)
		return err
	}); err != nil {
		return nil, fmt.Errorf("composeWrittenEmail: %w", err)
	}
	frame := mcDomain.Render(mcDomain.TextEmailLayout(), data, html.EscapeString)
	return &DocumentEmail{Subject: strings.TrimSpace(subject), HTML: mcDomain.WithMessage(frame, message, html.EscapeString),
		Text: strings.TrimSpace(message)}, nil
}

// shopTemplate is the shop's template made from key, nil when it has
// none (deleted, or not given yet): the built-in one goes then.
func (uc *ComposeDocumentEmailUseCase) shopTemplate(ctx context.Context, key string) (*mcDomain.MessageTemplate, error) {
	all, err := uc.templates.ListByTenant(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].DefaultKey == key {
			return &all[i], nil
		}
	}
	return nil, nil
}

// data is the shop's details and look, as every email has them.
func (uc *ComposeDocumentEmailUseCase) data(ctx context.Context) (map[string]any, error) {
	p, err := uc.profile.Get(ctx)
	if err != nil {
		return nil, err
	}
	data := storeVars(p)
	var look mcDomain.EmailLook
	if uc.look != nil {
		if look, err = uc.look.Get(ctx); err != nil {
			return nil, err
		}
	}
	merge(data, look.Variables())
	return data, nil
}

func (uc *ComposeDocumentEmailUseCase) shopLanguage(ctx context.Context) (locale.Locale, error) {
	if uc.settings == nil {
		return locale.English, nil
	}
	s, err := uc.settings.Execute(ctx)
	if err != nil {
		return "", err
	}
	return s.Language.OrDefault(), nil
}
