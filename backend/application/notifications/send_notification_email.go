package notifications

import (
	"context"
	"fmt"
	"strings"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/application/tenantemail"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type connectionLister interface {
	ListByTenant(ctx context.Context) ([]integrationsDomain.Connection, error)
}

// tenantSettingsGetter is application/settings' GetTenantSettingsUseCase
// narrowed to point of use -- the company language emails are written in.
type tenantSettingsGetter interface {
	Execute(ctx context.Context) (*settingsDomain.TenantSettings, error)
}

// SendNotificationEmailInput: a translated Type is written from Params in
// the company language; Subject/Body are the fallback for other types.
type SendNotificationEmailInput struct {
	Recipients []string
	Type       notificationsDomain.Type
	Params     map[string]any
	Subject    string
	Body       string
	Link       string // frontend-relative, e.g. "/sync-log"
}

// SendNotificationEmailUseCase emails one notification to the tenant's
// chosen recipients, through the tenant's own email connection when it has
// one (see tenantemail.Resolve). Run by the NotificationEmailRequested
// consumer, never inside the producer's transaction.
type SendNotificationEmailUseCase struct {
	db               *gorm.DB
	conns            connectionLister
	encryptionSecret string
	factory          messaging.EmailClientFactory
	fallback         messaging.Client
	appBaseURL       string
	settings         tenantSettingsGetter
	emails           appmc.Composer
}

// emails writes the email from the shop's Message Center template "Team
// notification" (#409).
func NewSendNotificationEmailUseCase(db *gorm.DB, conns connectionLister, encryptionSecret string, factory messaging.EmailClientFactory, fallback messaging.Client, appBaseURL string, settings tenantSettingsGetter, emails appmc.Composer) *SendNotificationEmailUseCase {
	return &SendNotificationEmailUseCase{
		db: db, conns: conns, encryptionSecret: encryptionSecret, factory: factory, fallback: fallback,
		appBaseURL: strings.TrimRight(appBaseURL, "/"), settings: settings, emails: emails,
	}
}

func (uc *SendNotificationEmailUseCase) Execute(ctx context.Context, in SendNotificationEmailInput) error {
	s, err := uc.settings.Execute(ctx)
	if err != nil {
		return fmt.Errorf("sendNotificationEmail: %w", err)
	}
	lang := s.Language

	var client messaging.Client
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		conns, err := uc.conns.ListByTenant(ctx)
		if err != nil {
			return err
		}
		client, err = tenantemail.Resolve(conns, uc.encryptionSecret, uc.factory, uc.fallback)
		return err
	})
	if err != nil {
		return fmt.Errorf("sendNotificationEmail: %w", err)
	}

	text := notificationsDomain.Text{Title: in.Subject, Message: in.Body}
	if translated, ok := in.Type.Render(lang, in.Params); ok {
		text = translated
	}
	email, err := uc.emails.Template(ctx, mcDomain.DefaultStaffNotification, lang, map[string]any{
		"title": text.Title, "message": text.Message, "link": uc.linkTo(in.Link),
	})
	if err != nil {
		return fmt.Errorf("sendNotificationEmail: %w", err)
	}
	for _, to := range in.Recipients {
		msg := messaging.Message{Channel: messaging.ChannelEmail, To: to, Subject: email.Subject, HTMLBody: email.HTML, Body: email.Text}
		if err := client.Send(ctx, msg); err != nil {
			return fmt.Errorf("sendNotificationEmail: send to %s: %w", to, err)
		}
	}
	return nil
}

// linkTo is the notification's page in the admin, or "" without one.
func (uc *SendNotificationEmailUseCase) linkTo(link string) string {
	if link == "" || uc.appBaseURL == "" {
		return ""
	}
	return uc.appBaseURL + link
}
