// Package refundroutes wires the routes refunds are paid back through
// (#295, part 2), in one place for the API (staff's refund actions, the
// refund replay) and the scheduler (the refund_dispatch job): the same
// order always gets the same route.
package refundroutes

import (
	"gorm.io/gorm"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
	"github.com/adirkuhn/commerceos/infrastructure/stripe"
)

// New is every refund route, tried in order: CommerceOS's own Stripe and
// Revolut connections first (the order's payment was taken there), then
// the WooCommerce shop the order was paid in.
func New(db *gorm.DB, encryptionSecret string, wooFactory integrationsDomain.WooClientFactory) omsDomain.RefundRoutes {
	connRepo := repositories.NewConnectionRepo(db)
	routes := appoms.PaymentProviderRefundRoutes(appoms.NewPaymentRefundClientResolver(db, connRepo,
		stripe.NewClientFactory(), revolut.NewClientFactory(), encryptionSecret))
	return append(routes, appchannels.NewWooRefundRoute(db,
		appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)),
		appchannels.NewWooConnectionClients(db, connRepo, wooFactory, encryptionSecret),
		repositories.NewSalesOrderLineItemRepo(db), repositories.NewWooRefundMethodRepo(db)))
}
