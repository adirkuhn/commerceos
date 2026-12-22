package invoices

import (
	"context"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// paymentRemoval deletes an invoice payment so that one recorded from
// its order's payment takes the order's payment along
// (appoms.SalesOrderPaymentRemovalUseCase.RemoveFromInvoice).
type paymentRemoval interface {
	RemoveFromInvoice(ctx context.Context, invoiceID, paymentID, userID string) error
}

// WithPaymentRemoval deletes payments through the shared removal of an
// order's payment; without it a payment is deleted on the invoice alone.
func (h *Handler) WithPaymentRemoval(r paymentRemoval) *Handler {
	h.removal = r
	return h
}

// PaymentRemoval is the removal of an order's payment both the order and
// the invoice routes use, over the invoice service svc (NewService).
func PaymentRemoval(db *gorm.DB, outbox eventrecord.Enqueuer, svc *appinvoices.Service) *appoms.SalesOrderPaymentRemovalUseCase {
	return appoms.NewSalesOrderPaymentRemovalUseCase(appoms.PaymentRemovalDeps{
		DB: db, Orders: repositories.NewSalesOrderRepo(db), Parts: repositories.NewSalesOrderPaymentRepo(db),
		Origins:    appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)),
		Invoices:   svc,
		Activities: repositories.NewSalesOrderActivityRepo(db),
		Locks:      repositories.NewPeriodsRepo(db),
		Shop:       repositories.NewTenantSettingsRepo(db),
		Outbox:     outbox,
	})
}
