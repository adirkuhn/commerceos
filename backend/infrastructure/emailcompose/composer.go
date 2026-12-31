// Package emailcompose builds the Message Center's email composer (#409)
// for the senders that send an email themselves, no rule: the documents,
// the shop's site, the customer pages.
package emailcompose

import (
	"gorm.io/gorm"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// New writes emails from the shop's Message Center templates, in the
// shop's details and look.
func New(db *gorm.DB) *appmc.ComposeDocumentEmailUseCase {
	return appmc.NewComposeDocumentEmailUseCase(db, repositories.NewMessageTemplateRepo(db), repositories.NewCompanyProfileRepo(db),
		appsettings.NewGetTenantSettingsUseCase(db, repositories.NewTenantSettingsRepo(db))).WithEmailLook(repositories.NewEmailLookRepo())
}
