package oms

import (
	"context"

	"gorm.io/gorm"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// messageCenterPreviewer is the Message Center's preview as packing's
// customerMessagePreviewer.
type messageCenterPreviewer struct {
	uc *appmc.PreviewTriggerMessageUseCase
}

func (p messageCenterPreviewer) Preview(ctx context.Context, subject string, payload map[string]any) (*appoms.CustomerMessageRender, error) {
	got, err := p.uc.Execute(ctx, subject, payload)
	if err != nil {
		return nil, err
	}
	return &appoms.CustomerMessageRender{
		State: string(got.State), TemplateName: got.TemplateName, Channel: string(got.Channel),
		Recipient: got.Recipient, Subject: got.Subject, Body: got.Body, Language: got.Language, Wanted: got.Wanted,
	}, nil
}

// newMessageCenterPreviewer reads what the automation engine reads, and
// sends nothing: no email or WhatsApp client.
func newMessageCenterPreviewer(db *gorm.DB) messageCenterPreviewer {
	engine := appmc.NewEvaluateAutomationRulesUseCase(
		db, repositories.NewAutomationRuleRepo(db), repositories.NewMessageTemplateRepo(db),
		appmc.OrderSources{
			SalesOrders: repositories.NewSalesOrderRepo(db), Origins: appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)),
			LineItems: repositories.NewSalesOrderLineItemRepo(db), Customers: repositories.NewCustomerRepo(db),
			Shipments: repositories.NewShipmentRepo(db), CarrierOverrides: repositories.NewShippingCarrierOverrideRepo(db),
			ProductNames: repositories.NewProductNameTranslationsRepo(db),
		},
		appmc.StoreSources{CompanyProfile: repositories.NewCompanyProfileRepo(db), Settings: repositories.NewTenantSettingsRepo(db)},
		repositories.NewConnectionRepo(db), nil, "", nil, nil, nil,
	).WithEmailLook(repositories.NewEmailLookRepo())
	return messageCenterPreviewer{uc: appmc.NewPreviewTriggerMessageUseCase(engine)}
}
