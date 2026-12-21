package assistanttools

import (
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"time"

	"gorm.io/gorm"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	"github.com/adirkuhn/commerceos/application/assistant/actions"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/infrastructure/kvk"
	"github.com/adirkuhn/commerceos/infrastructure/kvkweb"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	pmshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/vies"
)

// ProposalActions builds every change the assistant can propose, on the
// same use cases the quotes admin uses (see handlers/quotes.Register). db
// is the app's RLS-enforced connection; outboxRepo records the events the
// quote and order use cases raise when a proposal is confirmed. secret
// opens the shop's KVK key: a proposed customer is checked with VIES and
// KVK only when the shop switched those on.
func ProposalActions(db *gorm.DB, outboxRepo outbox.Repository, secret string) []appassistant.ProposalAction {
	quoteRepo := repositories.NewQuoteRepo(db)
	customerRepo := repositories.NewCustomerRepo(db)
	customers := appcustomers.NewGetCustomerUseCase(db, customerRepo)
	priceList := pmshandler.NewListPriceListUseCase(db)
	vatCodes := appbookkeeping.NewListVATCodesUseCase(db, repositories.NewVATCodeRepo(db))
	invoices := invoicehandler.NewService(db, outboxRepo)
	lookupRepo := repositories.NewLookupRepo()
	lookups := applookups.NewService(db, lookupRepo, lookupRepo, vies.New(), kvk.New(), kvkweb.Shared(), secret, outboxRepo)

	return []appassistant.ProposalAction{
		actions.NewCreateQuoteAction(priceList, customers,
			appquotes.NewCreateQuoteUseCase(db, quoteRepo, customers, outboxRepo), time.Now),
		actions.NewConvertQuoteAction(priceList,
			appquotes.NewGetQuoteUseCase(db, quoteRepo),
			appinventory.NewListWarehousesUseCase(db, repositories.NewWarehouseRepo(db)),
			appquotes.NewCheckQuoteStockUseCase(db, quoteRepo,
				appinventory.NewAllocateSaleStockUseCase(db, repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db), outboxRepo)),
			appquotes.NewConvertQuoteToSalesOrderUseCase(db, appquotes.ConvertQuoteDeps{
				Quotes: quoteRepo, Catalog: priceList, Customers: customers,
				Orders: omshandler.NewCreateSalesOrderUseCase(db, outboxRepo), Outbox: outboxRepo, Now: time.Now,
				VATCodes: vatCodes,
			}),
		),
		actions.NewCreateCustomerAction(appcustomers.NewListCustomersUseCase(db, customerRepo),
			appcustomers.NewCreateCustomerUseCase(db, customerRepo, outboxRepo), lookups),
		actions.NewCreateInvoiceAction(priceList, customers, vatCodes, invoices),
		actions.NewUpdateDraftAction(priceList, customers, vatCodes,
			appquotes.NewGetQuoteUseCase(db, quoteRepo), appquotes.NewUpdateQuoteUseCase(db, quoteRepo, customers, outboxRepo), invoices),
	}
}
