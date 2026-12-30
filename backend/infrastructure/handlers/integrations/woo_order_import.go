package integrations

import (
	"gorm.io/gorm"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// NewWooOrderImport is the production wiring of the one-order Woo import
// the API runs (the admin "fetch this order" and #384's on-demand fetch for
// a WhatsApp link): the same use case and parts the scheduled import has.
func NewWooOrderImport(db *gorm.DB, outboxRepo outbox.Repository, wooFactory integrationsDomain.WooClientFactory, encryptionSecret string) *appchannels.ImportWooOrdersUseCase {
	skuRepo := repositories.NewSKURepo(db)
	stockMovementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	lineItemRepo := repositories.NewSalesOrderLineItemRepo(db)
	linkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)
	origins := appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))
	costLedgerRecorder := costLedgerRecorderAdapter{uc: apppms.NewRecordCostLedgerMovementUseCase(
		db, skuRepo, repositories.NewSKUCostPriceLedgerRepo(db),
		appinventory.NewListBatchesUseCase(db, batchRepo, stockMovementRepo, repositories.NewWarehouseRepo(db)),
	)}
	stockRecorder := appinventory.NewRecordStockMovementUseCase(db, stockMovementRepo, outboxRepo, costLedgerRecorder)
	allocateStock := appinventory.NewAllocateSaleStockUseCase(db, stockMovementRepo, batchRepo, outboxRepo)
	updateOrder := appoms.NewUpdateSalesOrderUseCase(db, salesOrderRepo, origins, lineItemRepo, linkRepo, skuRepo, allocateStock, stockRecorder, outboxRepo)
	customerRepo := repositories.NewCustomerRepo(db)
	vatCodes := apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db),
		apposting.NewOrderProblems(repositories.NewPostingRepo(db), repositories.NewOutboxRepository(db), nil))
	return appchannels.NewImportWooOrdersUseCase(
		db, repositories.NewConnectionRepo(db), wooFactory, encryptionSecret,
		salesOrderRepo, origins, lineItemRepo, linkRepo, skuRepo, customerRepo,
		allocateStock, updateOrder, repositories.NewOutboxRepository(db), vatCodes,
	).WithParties(appparties.Finder{Kind: parties.Customer, Store: repositories.NewPartyRepo(db)}).
		WithCustomerEmailLock(customerRepo)
}
