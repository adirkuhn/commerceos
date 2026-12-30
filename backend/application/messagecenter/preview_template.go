package messagecenter

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type PreviewTemplateInput struct {
	TriggerSubject string
	Subject        string
	Body           string
	TextBody       string
	// Language is the language the words are in: the sample's status
	// name follows it ("" the sample as it is).
	Language locale.Locale
	// BrandColor is a main colour the email look settings are trying
	// before it is saved (#387); "" the shop's own.
	BrandColor string
}

// PreviewTemplate is a template rendered the way it will be sent.
type PreviewTemplate struct {
	Subject string
	HTML    string
	Text    string
}

// PreviewTemplateUseCase renders a (possibly unsaved) template with the
// trigger's sample data and the store's real details -- through the same
// renderer real sends use, so the preview matches the message.
type PreviewTemplateUseCase struct {
	db      *gorm.DB
	profile companyProfileReader
	// look is the shop's look in its emails (#387); nil the built-in one.
	look emailLookReader
}

func NewPreviewTemplateUseCase(db *gorm.DB, profile companyProfileReader) *PreviewTemplateUseCase {
	return &PreviewTemplateUseCase{db: db, profile: profile}
}

// WithEmailLook previews with the shop's own colour and logo (#387).
func (uc *PreviewTemplateUseCase) WithEmailLook(l emailLookReader) *PreviewTemplateUseCase {
	uc.look = l
	return uc
}

func (uc *PreviewTemplateUseCase) Execute(ctx context.Context, in PreviewTemplateInput) (*PreviewTemplate, error) {
	trigger, ok := mcDomain.TriggerFor(in.TriggerSubject)
	if !ok {
		return nil, fmt.Errorf("previewTemplate: %w", mcDomain.ErrInvalidTriggerSubject)
	}
	if in.Language != "" && !in.Language.Valid() {
		return nil, fmt.Errorf("previewTemplate: %w", mcDomain.ErrTemplateLanguageInvalid)
	}
	color, err := mcDomain.NormalizeBrandColor(in.BrandColor)
	if err != nil {
		return nil, fmt.Errorf("previewTemplate: %w", err)
	}
	data := trigger.SampleData()
	if _, ok := data["order_status_label"]; ok && in.Language != "" {
		data["order_status_label"] = mcDomain.OrderStatusLabel("processing", in.Language)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		p, err := uc.profile.Get(ctx)
		if err != nil {
			return err
		}
		merge(data, storeVars(p))
		var look mcDomain.EmailLook
		if uc.look != nil {
			if look, err = uc.look.Get(ctx); err != nil {
				return err
			}
		}
		if color != "" {
			look.Color = color
		}
		merge(data, look.Variables())
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("previewTemplate: %w", err)
	}
	tmpl := mcDomain.MessageTemplate{Body: in.Body, TextBody: in.TextBody}
	return &PreviewTemplate{
		Subject: renderSubject(in.Subject, data),
		HTML:    renderBody(tmpl.BodyFor(messaging.ChannelEmail), data, messaging.ChannelEmail),
		Text:    renderBody(tmpl.BodyFor(messaging.ChannelWhatsApp), data, messaging.ChannelWhatsApp),
	}, nil
}
