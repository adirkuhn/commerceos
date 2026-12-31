package main

import (
	"context"
	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	customersapp "github.com/adirkuhn/commerceos/application/customers"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	emailinapp "github.com/adirkuhn/commerceos/application/emailin"
	fxapp "github.com/adirkuhn/commerceos/application/fx"
	incomingapp "github.com/adirkuhn/commerceos/application/incoming"
	incomingreadapp "github.com/adirkuhn/commerceos/application/incomingread"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	orderrulesapp "github.com/adirkuhn/commerceos/application/orderrules"
	partiesapp "github.com/adirkuhn/commerceos/application/parties"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	suppliersapp "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/assistanttools"
	"github.com/adirkuhn/commerceos/infrastructure/bankfeeds"
	"github.com/adirkuhn/commerceos/infrastructure/ecb"
	"github.com/adirkuhn/commerceos/infrastructure/emailcompose"
	emailininfra "github.com/adirkuhn/commerceos/infrastructure/emailin"
	"log"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	channelsapp "github.com/adirkuhn/commerceos/application/channels"
	deadlettersapp "github.com/adirkuhn/commerceos/application/deadletters"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	invapp "github.com/adirkuhn/commerceos/application/inventory"
	invoicesapp "github.com/adirkuhn/commerceos/application/invoices"
	messagecenterapp "github.com/adirkuhn/commerceos/application/messagecenter"
	notificationsapp "github.com/adirkuhn/commerceos/application/notifications"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	pmsapp "github.com/adirkuhn/commerceos/application/pms"
	procurementapp "github.com/adirkuhn/commerceos/application/procurement"
	apppromotions "github.com/adirkuhn/commerceos/application/promotions"
	schedulerapp "github.com/adirkuhn/commerceos/application/scheduler"
	settingsapp "github.com/adirkuhn/commerceos/application/settings"
	shippingapp "github.com/adirkuhn/commerceos/application/shipping"
	taxapp "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/parties"
	schedulerDomain "github.com/adirkuhn/commerceos/domain/scheduler"
	"github.com/adirkuhn/commerceos/infrastructure/ai"
	bolinfra "github.com/adirkuhn/commerceos/infrastructure/bol"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/infrastructure/costhistory"
	"github.com/adirkuhn/commerceos/infrastructure/dlq"
	"github.com/adirkuhn/commerceos/infrastructure/evolutionapi"
	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	journalhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	mbimporthandler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/noop"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/smtp"
	ocrclient "github.com/adirkuhn/commerceos/infrastructure/ocr"
	"github.com/adirkuhn/commerceos/infrastructure/pdf"
	"github.com/adirkuhn/commerceos/infrastructure/publishers"
	"github.com/adirkuhn/commerceos/infrastructure/refundroutes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/woocommerce"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
)

// pollInterval is how often the scheduler checks for due schedules — not
// the schedules' own cadence (that's SyncSchedule.IntervalMinutes). Keeping
// this well under the shortest configurable interval (15m) means a due job
// never waits much past its NextRunAt.
const pollInterval = 60 * time.Second

// importJobPollInterval is separate and much shorter: manual import jobs
// are user-triggered (the "Import" button) and should start promptly, not
// wait up to a full minute the way a periodic sync schedule can afford to.
const importJobPollInterval = 5 * time.Second

// documentParsingJobPollInterval mirrors importJobPollInterval: a supplier
// document upload is also user-triggered and should start parsing promptly.
const documentParsingJobPollInterval = 5 * time.Second

// receivingParsingJobPollInterval mirrors documentParsingJobPollInterval: a
// supplier invoice upload is also user-triggered and should start parsing
// promptly.
const receivingParsingJobPollInterval = 5 * time.Second

// maxJobRetries caps how many times the startup recovery pass will requeue
// a job found stuck "running" (crash, redeploy) back to pending instead of
// failing it outright — see recoverOrphanedImportJobs and its two
// procurement siblings. Bounds a job whose own execution reliably crashes
// the scheduler process from requeuing itself forever.
const maxJobRetries = 3

func main() {
	cfg := config.Load()

	db, err := db.Open(cfg.DBDsn, 10)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}

	nc, err := nats.Connect(cfg.NatsURL)
	if err != nil {
		log.Fatalf("nats connect: %v", err)
	}
	defer nc.Drain()
	js, err := nc.JetStream()
	if err != nil {
		log.Fatalf("jetstream: %v", err)
	}
	if err := publishers.EnsureStream(js); err != nil {
		log.Fatalf("jetstream: %v", err)
	}
	if err := publishers.EnsureDLQStream(js); err != nil {
		log.Fatalf("jetstream: %v", err)
	}

	connRepo := repositories.NewConnectionRepo(db)
	wooFactory := woocommerce.NewFactory()
	categoryRepo := repositories.NewCategoryRepo(db)
	productRepo := repositories.NewProductRepo(db)
	variantRepo := repositories.NewVariantRepo(db)
	skuRepo := repositories.NewSKURepo(db)
	listingRepo := repositories.NewProductChannelListingRepo(db)
	syncLogRepo := repositories.NewSyncLogRepo(db)
	scheduleRepo := repositories.NewSyncScheduleRepo(db)
	movementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	warehouseRepo := repositories.NewWarehouseRepo(db)
	costPriceHistoryRepo := repositories.NewSKUCostPriceHistoryRepo(db)
	priceHistoryRepo := repositories.NewSKUPriceHistoryRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	importJobRepo := repositories.NewImportJobRepo(db)
	notificationRepo := repositories.NewNotificationRepo(db)
	mediaRepo := repositories.NewMediaRepo(db)
	fileStores := buildFileStores(cfg)
	// Public: product media anyone may see. Private: business documents.
	publicFiles, privateFiles := fileStores.Public, fileStores.Private
	uploadMediaUC := pmsapp.NewUploadMediaUseCase(db, productRepo, variantRepo, mediaRepo, publicFiles, outboxRepo)
	expireSalePriceUC := pmsapp.NewExpireSKUSalePriceUseCase(db, variantRepo, skuRepo, outboxRepo, priceHistoryRepo)
	expireBatchUC := invapp.NewExpireBatchUseCase(db, batchRepo, outboxRepo)
	promotionSKURepo := repositories.NewPromotionSKURepo(db)
	setPromotionSalePriceUC := pmsapp.NewSetPromotionSalePriceUseCase(db, variantRepo, skuRepo, outboxRepo, priceHistoryRepo)
	applyPromotionSKUUC := apppromotions.NewApplyPromotionSKUUseCase(db, skuRepo, setPromotionSalePriceUC, promotionSKURepo, outboxRepo)
	revertPromotionSKUUC := apppromotions.NewRevertPromotionSKUUseCase(db, setPromotionSalePriceUC, promotionSKURepo, outboxRepo)
	finishClearanceLinesUC := apppromotions.NewFinishClearanceLinesUseCase(
		db, invapp.NewListBatchesUseCase(db, batchRepo, movementRepo, warehouseRepo),
		promotionSKURepo, repositories.NewPromotionRepo(db), revertPromotionSKUUC, outboxRepo,
	)
	jobRepo := repositories.NewScheduledJobRepo(db)

	costLedgerRecorder := costLedgerRecorderAdapter{uc: pmsapp.NewRecordCostLedgerMovementUseCase(
		db, skuRepo, repositories.NewSKUCostPriceLedgerRepo(db), invapp.NewListBatchesUseCase(db, batchRepo, movementRepo, warehouseRepo),
	)}
	stockRecorderUC := invapp.NewRecordStockMovementUseCase(db, movementRepo, outboxRepo, costLedgerRecorder)
	settingsRepo := repositories.NewTenantSettingsRepo(db)
	stockLevelUC := invapp.NewGetSKUStockLevelUseCase(db, movementRepo, batchRepo, settingsRepo)
	// lineItemRepo is constructed here (earlier than the rest of procurement's
	// wiring below) because recalculateCostPricesUC needs it too.
	lineItemRepo := repositories.NewPurchaseOrderLineItemRepo(db)
	recalculateCostPricesUC := pmsapp.NewRecalculateCostPricesUseCase(
		db, skuRepo, variantRepo, productRepo, categoryRepo, settingsRepo, costPriceHistoryRepo,
		invapp.NewListBatchesUseCase(db, batchRepo, movementRepo, warehouseRepo),
		procurementapp.NewListReceivedCostLinesForSKUUseCase(db, lineItemRepo),
	)
	// The cost price follows the last receipt in the supplier cost history (COM-11).
	syncCostPriceFromHistoryUC := pmsapp.NewSyncCostPriceFromHistoryUseCase(db, skuRepo, costhistory.NewLastReceiptFromDB(db), outboxRepo)
	syncUnitCostFromCaseUC := pmsapp.NewSyncUnitCostFromCaseUseCase(db, skuRepo, variantRepo, repositories.NewSKUCostPriceLedgerRepo(db),
		invapp.NewListBatchesUseCase(db, batchRepo, movementRepo, warehouseRepo), outboxRepo)
	jobRunners := map[string]schedulerapp.JobRunner{
		schedulerDomain.JobExpiredSalePrices:      schedulerapp.NewRunExpiredSalePricesUseCase(db, skuRepo, expireSalePriceUC),
		schedulerDomain.JobExpiredBatches:         schedulerapp.NewRunExpiredBatchesUseCase(db, batchRepo, expireBatchUC),
		schedulerDomain.JobCostPriceRecalculation: schedulerapp.NewRunCostPriceRecalculationUseCase(db, skuRepo, recalculateCostPricesUC, syncUnitCostFromCaseUC, syncCostPriceFromHistoryUC),
		schedulerDomain.JobPromotionActivation:    schedulerapp.NewRunPromotionActivationUseCase(db, promotionSKURepo, applyPromotionSKUUC, revertPromotionSKUUC, promotionSKURepo, finishClearanceLinesUC),
	}
	runJobNowUC := schedulerapp.NewRunJobNowUseCase(db, jobRepo, jobRunners, outboxRepo)
	categoryLinkRepo := repositories.NewExternalCategoryLinkRepo(db)
	resolveCategoryLinkUC := channelsapp.NewResolveCategoryLinkUseCase(db, categoryLinkRepo, categoryRepo, repositories.NewOutboxRepository(db))
	pushUC := channelsapp.NewPushProductToWooUseCase(
		db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
		productRepo, variantRepo, skuRepo, listingRepo, syncLogRepo, stockLevelUC, mediaRepo, resolveCategoryLinkUC, repositories.NewOutboxRepository(db),
	).WithWooImages(repositories.NewWooImagesRepo()).WithWooCategories(repositories.NewWooCategoriesRepo())
	vatCodes := repositories.NewVATCodeRepo(db)
	taxLinkRepo := repositories.NewExternalTaxClassLinkRepo(db)
	importUC := channelsapp.NewImportWooProductsUseCase(
		db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
		categoryRepo, productRepo, variantRepo, skuRepo, listingRepo, syncLogRepo, stockRecorderUC, uploadMediaUC,
		vatCodes, taxLinkRepo, repositories.NewOutboxRepository(db),
	).WithDedupe(pmsapp.SKUFinder{Store: skuRepo})
	// Notifications honour each tenant's delivery preferences (bell and/or
	// email); the email half is sent by NotificationEmailConsumer below.
	notifyUC := notificationsapp.NewDeliverNotificationUseCase(db, notificationRepo, repositories.NewNotificationPreferencesRepo(db), outboxRepo)

	poRepo := repositories.NewPurchaseOrderRepo(db)
	documentRepo := repositories.NewPurchaseOrderDocumentRepo(db)
	parsingJobRepo := repositories.NewDocumentParsingJobRepo(db)
	aliasRepo := repositories.NewSupplierProductAliasRepo(db)
	matchUC := procurementapp.NewMatchExtractedLineItemsUseCase(skuRepo, productRepo, variantRepo, aliasRepo)
	pdfExtractor := pdf.NewGxPDFExtractor()
	// ocrService reads scans and photos (cmd/ocrd); without OCR_URL it is
	// unavailable and only e-invoices and PDF text are read.
	ocrService := ocrclient.New(cfg.OCRURL)
	// aiParserResolver looks up each job's own tenant's AIConnection (see
	// integrations.AIConnection) and builds the matching adapter -- resolves
	// to nil when the tenant hasn't configured a provider, so PDFs then fail
	// clearly with procurement.ErrAIParsingNotConfigured instead of the job
	// crashing; CSV/XLSX parsing and exact-SKU/alias matching both work with
	// no AI configured at all.
	aiConnRepo := repositories.NewAIConnectionRepo(db)
	aiParserResolver := ai.NewParserResolver(db, aiConnRepo, cfg.IntegrationsEncryptionSecret)
	runDocumentParsingJobUC := procurementapp.NewRunDocumentParsingJobUseCase(
		db, poRepo, lineItemRepo, documentRepo, matchUC, privateFiles, pdfExtractor, aiParserResolver, outboxRepo,
	).WithOCR(ocrService).WithParties(repositories.NewCompanyProfileRepo(db), repositories.NewSupplierRepo(db))

	receivingRecordRepo := repositories.NewReceivingRecordRepo(db)
	receivingJobRepo := repositories.NewReceivingParsingJobRepo(db)
	discrepancyRepo := repositories.NewReceivingDiscrepancyRepo(db)
	runReceivingParsingJobUC := procurementapp.NewRunReceivingParsingJobUseCase(
		db, receivingRecordRepo, lineItemRepo, discrepancyRepo, privateFiles, pdfExtractor, aiParserResolver, outboxRepo,
	).WithOCR(ocrService)

	processedEventRepo := repositories.NewProcessedEventRepo(db)
	bolOverrideRepo := repositories.NewBolProductOverrideRepo(db)
	bolContentRepo := repositories.NewBolProductContentRepo(db)
	pushBolUC := channelsapp.NewPushProductToBolUseCase(
		db, connRepo, bolinfra.NewClientFactory(), cfg.IntegrationsEncryptionSecret, productRepo, variantRepo, skuRepo, listingRepo, bolOverrideRepo, repositories.NewBolVariantOverrideRepo(db), bolContentRepo, syncLogRepo, stockLevelUC, notifyUC, repositories.NewOutboxRepository(db),
		taxapp.NewTaxRateResolver(vatCodes),
	)
	// syncStockUC is built here (moved up from its stockChangedConsumer
	// wiring further below) so syncProductUC can use it as its stock
	// catch-up dependency for reactivation after a gated period -- see
	// SyncProductToChannelsUseCase's doc comment.
	syncStockUC := channelsapp.NewSyncStockToChannelsUseCase(
		db, skuRepo, variantRepo, listingRepo, syncLogRepo, connRepo, wooFactory, stockLevelUC, cfg.IntegrationsEncryptionSecret, pushBolUC, repositories.NewOutboxRepository(db),
	)
	syncProductUC := channelsapp.NewSyncProductToChannelsUseCase(
		db, productRepo, variantRepo, skuRepo, listingRepo, syncLogRepo, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret, pushUC, mediaRepo, resolveCategoryLinkUC, pushBolUC, pushBolUC, syncStockUC, stockLevelUC, repositories.NewOutboxRepository(db),
	).WithWooImages(repositories.NewWooImagesRepo()).WithWooCategories(repositories.NewWooCategoriesRepo())
	salesChannelRepo := repositories.NewSalesChannelRepo(db)
	salesChannelOverrideRepo := repositories.NewSalesChannelProductOverrideRepo(db)
	enrollProductUC := channelsapp.NewEnrollProductInChannelsUseCase(db, productRepo, salesChannelRepo, salesChannelOverrideRepo, pushUC, pushBolUC)
	productChangedConsumer := consumers.NewProductChangedConsumer(processedEventRepo, enrollProductUC, syncProductUC, js)
	// Durable name persists this subscription's delivery cursor in
	// JetStream across scheduler restarts — a redeploy resumes from where
	// it left off instead of replaying (or losing) everything. MaxDeliver
	// caps redelivery at consumers.MaxDeliverBeforeDeadLetter -- past that,
	// nakOrDeadLetter routes the message to the DLQ stream instead of
	// nacking it into another attempt already proven to fail. BackOff
	// paces those redeliveries instead of hammering the handler at flat
	// ~30s (AckWait's default) intervals.
	if sub := subscribeConsumer(js, events.ProductChanged{}.EventName(), "product-changed-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, productChangedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	deleteProductFromChannelsUC := channelsapp.NewDeleteProductFromChannelsUseCase(db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret, repositories.NewOutboxRepository(db))
	productDeletedConsumer := consumers.NewProductDeletedConsumer(processedEventRepo, deleteProductFromChannelsUC, js)
	if sub := subscribeConsumer(js, events.ProductDeleted{}.EventName(), "product-deleted-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, productDeletedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	variantUnlistedConsumer := consumers.NewVariantUnlistedConsumer(processedEventRepo, channelsapp.NewDeleteVariantFromChannelsUseCase(
		channelsapp.NewWooConnectionClients(db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret),
	), js)
	if sub := subscribeConsumer(js, events.VariantUnlisted{}.EventName(), "variant-unlisted-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, variantUnlistedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	repricePackagesUC := pmsapp.NewRepriceWeightPackagesUseCase(db, skuRepo, variantRepo,
		pmsapp.NewUpdateSKUUseCase(db, variantRepo, skuRepo, outboxRepo, priceHistoryRepo))
	perKiloConsumer := consumers.NewSKUPricePerKiloChangedConsumer(processedEventRepo, repricePackagesUC, js)
	if sub := subscribeConsumer(js, events.SKUPricePerKiloChanged{}.EventName(), "weight-package-repricer-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, perKiloConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A unit sold out of a sealed case takes the case's cost: when a case's
	// cost changes and when a case link is made or changed (product changed).
	for _, c := range []struct {
		subject  string
		consumer *consumers.UnitCostFromCaseConsumer
	}{
		{events.SKUCostPriceChanged.Subject, consumers.NewUnitCostOnCaseCostChangedConsumer(processedEventRepo, syncUnitCostFromCaseUC, js)},
		{events.SKUInventoryCostChanged.Subject, consumers.NewUnitCostOnCaseInventoryCostChangedConsumer(processedEventRepo, syncUnitCostFromCaseUC, js)},
		{events.ProductChanged{}.EventName(), consumers.NewUnitCostOnProductChangedConsumer(processedEventRepo, syncUnitCostFromCaseUC, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// Each goods receipt joins the SKU's cost history by supplier (COM-11).
	recordSupplierCostUC := procurementapp.NewRecordGoodsReceivedCostUseCase(db, lineItemRepo, poRepo,
		repositories.NewSupplierCostRepo(db), outboxRepo)
	supplierCostConsumer := consumers.NewSupplierCostOnGoodsReceivedConsumer(processedEventRepo, recordSupplierCostUC, js)
	if sub := subscribeConsumer(js, events.GoodsReceived{}.EventName(), supplierCostConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, supplierCostConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A booking correction takes received stock back off a PO line.
	reversalConsumer := consumers.NewSupplierCostOnReceiptCorrectedConsumer(processedEventRepo,
		procurementapp.NewReverseGoodsReceivedCostUseCase(db, repositories.NewSupplierCostRepo(db), outboxRepo), js)
	if sub := subscribeConsumer(js, events.GoodsReceiptCorrected.Subject, reversalConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, reversalConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}
	// A cost correction referencing a PO line reprices it in the history.
	correctionConsumer := consumers.NewSupplierCostOnCostCorrectedConsumer(processedEventRepo,
		procurementapp.NewCorrectSupplierCostUseCase(db, repositories.NewSupplierCostRepo(db), outboxRepo), js)
	if sub := subscribeConsumer(js, events.SKUInventoryCostChanged.Subject, correctionConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, correctionConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}
	costPriceFromHistoryConsumer := consumers.NewCostPriceOnSupplierCostRecordedConsumer(processedEventRepo, syncCostPriceFromHistoryUC, js)
	if sub := subscribeConsumer(js, events.SupplierCostRecorded.Subject, costPriceFromHistoryConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, costPriceFromHistoryConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A product deleted in WooCommerce is created again when its sales
	// channel still allows it, else left marked missing (COM-18).
	handleMissingListingUC := channelsapp.NewHandleMissingListingUseCase(db, listingRepo, productRepo,
		salesChannelRepo, salesChannelOverrideRepo, pushUC, outboxRepo)
	missingListingConsumer := consumers.NewMissingListingConsumer(processedEventRepo, handleMissingListingUC, js)
	if sub := subscribeConsumer(js, events.ProductListingOrphaned.Subject, missingListingConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, missingListingConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	stockChangedConsumer := consumers.NewInventoryStockChangedConsumer(processedEventRepo, syncStockUC, js)
	if sub := subscribeConsumer(js, events.InventoryStockChanged{}.EventName(), "inventory-stock-changed-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, stockChangedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// Staff alerts as a product runs low or out of stock (#341).
	productStockAlertConsumer := consumers.NewProductStockAlertConsumer(processedEventRepo,
		invapp.NewWatchProductStockUseCase(db, repositories.NewProductStockAlertRepo(), repositories.NewProductStockAlertRepo(), outboxRepo, cfg.FrontendBaseURL), js)
	if sub := subscribeConsumer(js, events.InventoryStockChanged{}.EventName(), "inventory-stock-changed-stock-alerts",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, productStockAlertConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}
	clearancePromotionStockConsumer := consumers.NewClearancePromotionStockConsumer(processedEventRepo, finishClearanceLinesUC, js)
	if sub := subscribeConsumer(js, events.InventoryStockChanged{}.EventName(), "inventory-stock-changed-clearance-promotions",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, clearancePromotionStockConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	stockExpiryBellConsumer := consumers.NewStockExpiryBellConsumer(processedEventRepo, notificationsapp.NewNotifyStockCloseToExpiryUseCase(notifyUC), js)
	if sub := subscribeConsumer(js, events.StockCloseToExpiryReported{}.EventName(), consumers.StockExpiryBellConsumerName,
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, stockExpiryBellConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A refused Bol push sets the old offer to stock 0 and tells the shop (GitHub issue 178).
	bolPushRefusedConsumer := consumers.NewBolPushRefusedConsumer(processedEventRepo, channelsapp.NewHandleBolPushRefusedUseCase(processedEventRepo,
		channelsapp.NewZeroRefusedBolOfferStockUseCase(db, listingRepo,
			channelsapp.NewBolConnectionClients(db, connRepo, bolinfra.NewClientFactory(), cfg.IntegrationsEncryptionSecret), outboxRepo),
		channelsapp.NewNotifyBolPushRefusedUseCase(notifyUC)), js)
	if sub := subscribeConsumer(js, events.BolOfferPushRefused.Subject, consumers.BolPushRefusedConsumerName,
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, bolPushRefusedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// Items added to an order after its invoice was issued that are on no document: the shop is told (#337).
	linesNotInvoicedConsumer := consumers.NewLinesNotInvoicedConsumer(processedEventRepo, invoicesapp.NewNotifyLinesNotInvoicedUseCase(notifyUC), js)
	if sub := subscribeConsumer(js, events.InvoiceLinesNotInvoiced.Subject, consumers.LinesNotInvoicedConsumerName,
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, linesNotInvoicedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	ensureStockExpiryDefaultsUC := messagecenterapp.NewEnsureStockExpiryDefaultsUseCase(db, repositories.NewAutomationRuleRepo(db), repositories.NewMessageTemplateRepo(db),
		outboxRepo, settingsapp.NewGetTenantSettingsUseCase(db, settingsRepo))
	stockExpiryDefaultsConsumer := consumers.NewStockExpiryDefaultsConsumer(processedEventRepo, ensureStockExpiryDefaultsUC, js)
	if sub := subscribeConsumer(js, events.TenantSettingsUpdated.Subject, consumers.StockExpiryDefaultsConsumerName,
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, stockExpiryDefaultsConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// Every tenant gets the Message Center defaults (templates + enabled
	// rules) once; this pass covers tenants that existed before them.
	mcSetupRepo := repositories.NewMessageCenterSetupRepo(db)
	ensureMessageCenterDefaultsUC := messagecenterapp.NewEnsureMessageCenterDefaultsUseCase(db, repositories.NewMessageTemplateRepo(db),
		repositories.NewAutomationRuleRepo(db), mcSetupRepo, outboxRepo, settingsapp.NewGetTenantSettingsUseCase(db, settingsRepo))
	go func() {
		if err := messagecenterapp.NewSeedMessageCenterDefaultsUseCase(db, mcSetupRepo, ensureMessageCenterDefaultsUC).Execute(context.Background()); err != nil {
			log.Printf("scheduler: seeding Message Center defaults: %v", err)
		}
	}()

	orderOrigins := appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))
	pushSalesOrderStatusUC := channelsapp.NewPushSalesOrderStatusToChannelsUseCase(db, repositories.NewSalesOrderRepo(db), repositories.NewShipmentRepo(db), repositories.NewShippingCarrierOverrideRepo(db), connRepo, orderOrigins, wooFactory, cfg.IntegrationsEncryptionSecret, repositories.NewOutboxRepository(db), settingsRepo)
	salesOrderStatusChangedConsumer := consumers.NewSalesOrderStatusChangedConsumer(processedEventRepo, pushSalesOrderStatusUC, js)
	if sub := subscribeConsumer(js, events.SalesOrderStatusChanged{}.EventName(), "sales-order-status-changed-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, salesOrderStatusChangedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// jobRunners was built before syncProductUC/syncStockUC existed --
	// added here instead of at its original declaration. Safe to mutate
	// after being handed to runJobNowUC: that's the same map by reference,
	// and nothing reads from it until the poll loop starts further down.
	resyncProductToChannelsUC := channelsapp.NewResyncProductToChannelsUseCase(db, variantRepo, skuRepo, syncProductUC, syncStockUC, enrollProductUC)
	jobRunners[schedulerDomain.JobResyncAllProductsToChannels] = schedulerapp.NewRunResyncProductsToChannelsUseCase(db, listingRepo, resyncProductToChannelsUC)

	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	salesOrderLineItemRepo := repositories.NewSalesOrderLineItemRepo(db)
	salesOrderLinkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)
	customerRepo := repositories.NewCustomerRepo(db)
	allocateStockUC := invapp.NewAllocateSaleStockUseCase(db, movementRepo, batchRepo, outboxRepo)
	updateSalesOrderUC := appoms.NewUpdateSalesOrderUseCase(
		db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), salesOrderLineItemRepo, salesOrderLinkRepo, skuRepo, allocateStockUC, stockRecorderUC, outboxRepo,
	)
	jobRunners[schedulerDomain.JobReconcileFulfilledOrders] = schedulerapp.NewReconcileFulfilledOrdersUseCase(db, salesOrderRepo, updateSalesOrderUC)
	jobRunners[schedulerDomain.JobRepushWooOrderStatuses] = channelsapp.NewRepushWooOrderStatusesUseCase(db, salesOrderRepo, orderOrigins,
		channelsapp.NewWooConnectionClients(db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret), pushSalesOrderStatusUC)
	// Daily dead-letter alert (COM-14): reads both DLQ streams by sequence,
	// never through a consumer, and notifies each affected tenant.
	jsDLQ, err := jetstream.New(nc)
	if err != nil {
		log.Fatalf("scheduler: jetstream: %v", err)
	}
	// Recurring invoices: made on their date, sent when set to; as the shop.
	var documentsEmail messaging.Client = dochttp.NoEmail{}
	if cfg.SMTPHost != "" {
		documentsEmail = smtp.NewClient(smtp.Config{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom})
	}
	documentsUC := dochttp.NewService(db, outboxRepo, dochttp.NewMailer(db, cfg.IntegrationsEncryptionSecret, documentsEmail), cfg.FrontendBaseURL)
	jobRunners[schedulerDomain.JobRecurringInvoices] = schedulerapp.NewRunRecurringInvoicesUseCase(invoicehandler.NewService(db, outboxRepo), documentsUC)
	// Payment reminders: daily, as the shop, by each invoice's workflow.
	jobRunners[schedulerDomain.JobInvoiceReminders] = schedulerapp.NewRunInvoiceRemindersUseCase(invoicehandler.NewService(db, outboxRepo), documentsUC)
	// Planned invoice emails: every few minutes, as the shop.
	jobRunners[schedulerDomain.JobInvoiceScheduledSends] = schedulerapp.NewRunInvoiceScheduledSendsUseCase(invoicehandler.NewService(db, outboxRepo), documentsUC, time.Now)
	// Planned quote and order confirmation emails: every few minutes, as the shop.
	jobRunners[schedulerDomain.JobDocumentScheduledSends] = schedulerapp.NewRunDocumentScheduledSendsUseCase(documentsUC, appdocuments.SendQuote, appdocuments.SendOrder)

	// Order -> invoice rules: an order made or changing status is invoiced
	// by the first of the shop's rules it matches.
	orderRules := repositories.NewOrderRuleRepo(db)
	orderRuleApplier := orderrulesapp.NewApplier(orderrulesapp.Deps{
		DB: db, Rules: orderRules, Settings: orderRules, Orders: salesOrderRepo, Origins: orderOrigins, Methods: repositories.NewPaymentMethodRepo(db),
		Activities: repositories.NewSalesOrderActivityRepo(db), Invoices: invoicehandler.NewService(db, outboxRepo),
		Mailer: documentsUC, Notifier: notifyUC, Outbox: outboxRepo, VATCodes: repositories.NewVATCodeRepo(db),
	})
	for _, c := range []struct {
		subject  string
		consumer *consumers.OrderInvoiceRuleConsumer
	}{
		{events.SalesOrderCreated.Subject, consumers.NewOrderRuleSalesOrderCreatedConsumer(processedEventRepo, orderRuleApplier, js)},
		{events.SalesOrderStatusChanged{}.EventName(), consumers.NewOrderRuleSalesOrderStatusChangedConsumer(processedEventRepo, orderRuleApplier, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// An order placed in a language (storefront checkout, a webshop's
	// order), or given another by its customer in the shop later, becomes
	// its customer's language unless staff set theirs by hand (#386).
	customerLanguageUC := customersapp.NewCustomerLanguageUseCase(db, customerRepo, outboxRepo)
	for _, c := range []struct {
		subject  string
		consumer *consumers.CustomerOrderLanguageConsumer
	}{
		{events.SalesOrderCreated.Subject, consumers.NewCustomerLanguageSalesOrderCreatedConsumer(processedEventRepo, customerLanguageUC, js)},
		{events.ChannelOrderImported.Subject, consumers.NewCustomerLanguageOrderImportedConsumer(processedEventRepo, customerLanguageUC, js)},
		{events.SalesOrderLanguageChanged.Subject, consumers.NewCustomerLanguageOrderLanguageChangedConsumer(processedEventRepo, customerLanguageUC, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}
	// Staff chose the packing message's language and asked to remember
	// it: it becomes the customer's.
	customerMessageLanguage := consumers.NewCustomerMessageLanguageConsumer(processedEventRepo, customerLanguageUC, js)
	if sub := subscribeConsumer(js, events.SalesOrderItemsChanged.Subject, customerMessageLanguage.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, customerMessageLanguage.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// An order's invoice paid in full (by hand or a bank match) marks the
	// order paid; a deleted payment that opens the invoice again takes it back.
	invoicePaymentSync := appoms.NewInvoicePaymentSyncUseCase(db, repositories.NewInvoiceRepo(db),
		appoms.NewSalesOrderPaymentUseCase(db, salesOrderRepo, updateSalesOrderUC, repositories.NewSalesOrderActivityRepo(db), outboxRepo))
	for _, c := range []struct {
		subject  string
		consumer *consumers.OrderInvoicePaymentConsumer
	}{
		{events.InvoicePaymentRecorded.Subject, consumers.NewOrderInvoicePaymentRecordedConsumer(processedEventRepo, invoicePaymentSync, js)},
		{events.InvoicePaymentDeleted.Subject, consumers.NewOrderInvoicePaymentDeletedConsumer(processedEventRepo, invoicePaymentSync, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// An order's refund recorded or paid back (#295): its draft invoice
	// takes it off its lines, its issued invoice gets the negative payment.
	refundInvoices := invoicehandler.NewService(db, outboxRepo)
	for _, c := range []struct {
		subject  string
		consumer *consumers.OrderRefundInvoiceConsumer
	}{
		{events.SalesOrderRefundCreated.Subject, consumers.NewOrderRefundCreatedInvoiceConsumer(processedEventRepo, refundInvoices, js)},
		{events.SalesOrderRefundPaid.Subject, consumers.NewOrderRefundPaidInvoiceConsumer(processedEventRepo, refundInvoices, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// A line added to an order while picking or packing (#335): its draft
	// invoice takes it, net of the refunds it came off.
	orderLineInvoices := consumers.NewOrderLineInvoiceConsumer(processedEventRepo, refundInvoices, js)
	if sub := subscribeConsumer(js, events.SalesOrderLineItemAdded.Subject, orderLineInvoices.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, orderLineInvoices.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// Incoming documents: a new draft's file, or one asked to be read again,
	// is read and the draft filled in (OCR when OCR_URL is set; the shop's
	// AI connection only when it has one).
	incomingRepo := repositories.NewIncomingDocumentRepo(db)
	incomingReader := incomingreadapp.NewReader(incomingreadapp.Deps{
		DB: db, Documents: incomingRepo, Recognitions: incomingRepo, Memory: incomingRepo,
		Suppliers: repositories.NewSupplierRepo(db), VATCodes: vatCodes, Company: repositories.NewCompanyProfileRepo(db), Shop: settingsRepo,
		Files: privateFiles, TextLayer: pdfExtractor, OCR: ocrService, AI: aiParserResolver, Outbox: outboxRepo,
	})
	for _, c := range []struct {
		subject  string
		consumer *consumers.IncomingReadConsumer
	}{
		{events.IncomingDocumentCreated.Subject, consumers.NewIncomingReadDocumentCreatedConsumer(processedEventRepo, incomingReader, js)},
		{events.IncomingDocumentReadRequested.Subject, consumers.NewIncomingReadRequestedConsumer(processedEventRepo, incomingReader, js)},
	} {
		if sub := subscribeConsumer(js, c.subject, c.consumer.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.consumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// Mail for incoming documents: every shop's mailbox, every few
	// minutes; each mail's files become drafts read like uploads.
	incomingSupplierRepo := repositories.NewSupplierRepo(db)
	incomingByMail := incomingapp.NewService(db, incomingRepo, repositories.NewVATCodeRepo(db), repositories.NewTenantSettingsRepo(db), privateFiles, outboxRepo).
		WithReading(incomingRepo, incomingRepo, incomingSupplierRepo, suppliersapp.NewCreateSupplierUseCase(db, incomingSupplierRepo, outboxRepo)).
		WithSupplierMatching(partiesapp.Finder{Kind: parties.Supplier, Store: repositories.NewPartyRepo(db)}).
		WithEmails(incomingRepo).
		// A file mailed again, or mailed after it was uploaded or imported,
		// links to the document holding it rather than being stored twice.
		WithDedupe(incomingapp.Dedupe{Store: incomingRepo, Refs: repositories.NewPartyRepo(db), Merger: incomingRepo,
			Bookings: incomingRepo, Locks: repositories.NewPeriodsRepo(db)})
	// Mail that is no bill (only text, no bill word, amount or known
	// supplier) and mail from an ignored sender is skipped and listed.
	mailFilters := repositories.NewIncomingMailFilterRepo(db)
	jobRunners[schedulerDomain.JobIncomingEmail] = emailinapp.NewPoller(emailinapp.PollDeps{
		DB: db, Mailboxes: repositories.NewIncomingMailboxRepo(db), Dialer: emailininfra.IMAP{}, Secret: cfg.IntegrationsEncryptionSecret,
		Parse: emailininfra.Parse, BodyPDF: emailininfra.BodyPDF, Documents: incomingByMail, Senders: mailFilters, Skipped: mailFilters,
		Notifier: notifyUC, Outbox: outboxRepo,
		// Read receipts for the shop's emails mark them read, never
		// become documents.
		ParseReceipt: emailininfra.ParseReceipt,
		Receipts:     messagecenterapp.NewRecordReadReceiptUseCase(db, repositories.NewReadReceiptRepo(db), outboxRepo, time.Now),
	})

	// Live bank connections: read once a day, consents warned of a week
	// before they end, for each shop that switched them on in its settings.
	// Built where the API builds it, so the daily sync also matches the
	// payouts that providers' reports booked when their bank row arrives.
	bankSvc := bankhandler.NewService(db, outboxRepo, bankfeeds.New(cfg.IntegrationsEncryptionSecret, cfg.FrontendBaseURL), notifyUC)
	jobRunners[schedulerDomain.JobBankSync] = bankSvc.Syncer()
	// Payment providers' payout reports (#329), read with the same service
	// as an uploaded report, so payouts are added and booked alike.
	jobRunners[schedulerDomain.JobPayoutReportSync] = bankhandler.PayoutSyncs(db, outboxRepo, bankSvc, cfg.IntegrationsEncryptionSecret)

	// The journal: documents post as their events arrive, and once a day
	// whatever was missed; a document that cannot post waits as a problem
	// on the Bookkeeping page.
	postingSvc := journalhandler.NewPostingService(db, outboxRepo)
	jobRunners[schedulerDomain.JobJournalPosting] = postingSvc.Runner()
	// Imports from Moneybird run in a lane of their own (runMoneybirdImports):
	// a run works for minutes, and the jobs above must not wait for it.
	moneybirdImports := mbimporthandler.NewService(db, outboxRepo, privateFiles, cfg.IntegrationsEncryptionSecret)
	// ECB reference rates, for the shops that switched them on.
	jobRunners[schedulerDomain.JobECBRates] = fxapp.NewService(fxapp.Deps{
		DB: db, Rates: repositories.NewExchangeRateRepo(db), Settings: repositories.NewFXSettingsRepo(),
		Shop: repositories.NewTenantSettingsRepo(db), Feed: ecb.New(), Outbox: outboxRepo,
	}).ECBRunner()
	for subject := range consumers.JournalPostingRoutes {
		c := consumers.NewJournalPostingConsumer(subject, processedEventRepo, postingSvc, js)
		if sub := subscribeConsumer(js, subject, c.Name(),
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, c.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	jobRunners[schedulerDomain.JobCheckDeadLetters] = deadlettersapp.NewCheckDeadLettersUseCase(dlq.NewStore(jsDLQ), notifyUC, time.Now)

	// Bol orders: once the carrier has the parcel, tell Bol (transporter +
	// track & trace, or a correction after a replaced label) so the order
	// closes there too, and poll Bol for the outcome.
	bolClients := channelsapp.NewBolConnectionClients(db, connRepo, bolinfra.NewClientFactory(), cfg.IntegrationsEncryptionSecret)
	bolConfirmationRepo := repositories.NewBolShipmentConfirmationRepo(db)
	confirmBolShipmentUC := channelsapp.NewConfirmBolShipmentUseCase(db, salesOrderRepo, repositories.NewShipmentRepo(db), bolConfirmationRepo, bolClients, orderOrigins, outboxRepo, time.Now)
	bolShipmentConfirmationConsumer := consumers.NewBolShipmentConfirmationConsumer(processedEventRepo, confirmBolShipmentUC, js)
	if sub := subscribeConsumer(js, events.ShipmentFulfillmentSignal{}.EventName(), "bol-shipment-confirmation-on-carrier-scan",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, bolShipmentConfirmationConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}
	jobRunners[schedulerDomain.JobStockExpiryReport] = schedulerapp.NewRunStockExpiryReportUseCase(db, settingsRepo,
		invapp.NewReportStockCloseToExpiryUseCase(db, repositories.NewExpiringStockRepo(db), outboxRepo, time.Now))
	jobRunners[schedulerDomain.JobCheckBolShipmentConfirmations] = channelsapp.NewCheckBolShipmentConfirmationsUseCase(db, bolConfirmationRepo, bolClients, outboxRepo, time.Now)
	jobRunners[schedulerDomain.JobRecheckBolForSale] = channelsapp.NewRecheckBolForSaleUseCase(db, listingRepo, productRepo, bolClients, notifyUC, outboxRepo, time.Now)
	// Refunds (#295): pay pending ones back through their route, one at a
	// time, reading the route before every send; read unclear ones again.
	jobRunners[schedulerDomain.JobRefundDispatch] = appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
		DB: db, Refunds: repositories.NewSalesOrderRefundRepo(db), Orders: repositories.NewSalesOrderRepo(db),
		LineItems: repositories.NewSalesOrderLineItemRepo(db), Outbox: outboxRepo,
		Routes: refundroutes.New(db, cfg.IntegrationsEncryptionSecret, wooFactory),
	})

	lineVATCodes := taxapp.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db), apposting.NewOrderProblems(repositories.NewPostingRepo(db), repositories.NewOutboxRepository(db), nil))
	// Customers a web shop delivers that are here already, from another
	// source, are linked to them instead of created again.
	customerParties := partiesapp.Finder{Kind: parties.Customer, Store: repositories.NewPartyRepo(db)}
	ordersImportUC := channelsapp.NewImportWooOrdersUseCase(
		db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
		salesOrderRepo, orderOrigins, salesOrderLineItemRepo, salesOrderLinkRepo, skuRepo, customerRepo,
		allocateStockUC, updateSalesOrderUC, repositories.NewOutboxRepository(db), lineVATCodes,
	).WithParties(customerParties).WithCustomerEmailLock(customerRepo)
	customersImportUC := channelsapp.NewImportWooCustomersUseCase(db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret, customerRepo, repositories.NewOutboxRepository(db)).
		WithParties(customerParties)
	runManualWooImportUC := channelsapp.NewRunManualWooImportUseCase(importUC, customersImportUC, ordersImportUC)

	shipmentReconcileUC := shippingapp.NewReconcileShipmentsUseCase(
		db, repositories.NewShipmentRepo(db), repositories.NewShipmentStatusEventRepo(db),
		connRepo, salesOrderRepo, carriers.NewDefaultRegistry(), cfg.IntegrationsEncryptionSecret,
		outboxRepo,
	).WithMessageStages(repositories.NewShipmentMessageStageRepo()).
		WithCarrierEvents(repositories.NewCarrierEventRepo())

	applyShipmentFulfillmentSignalUC := shippingapp.NewApplyShipmentFulfillmentSignalUseCase(db, salesOrderRepo, updateSalesOrderUC)
	shipmentFulfillmentSignalConsumer := consumers.NewShipmentFulfillmentSignalConsumer(processedEventRepo, applyShipmentFulfillmentSignalUC, js)
	if sub := subscribeConsumer(js, events.ShipmentFulfillmentSignal{}.EventName(), "shipment-fulfillment-signal-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, shipmentFulfillmentSignalConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A confirmed warehouse handover: a courier's orders are assigned to
	// the courier (deliveries' assignment use case), then every order is
	// marked Shipped through the same path as a carrier's first scan.
	handoverAssigner := appdeliveries.NewAssignmentsUseCase(db,
		appoms.NewGetSalesOrderUseCase(db, salesOrderRepo, repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderPaymentRepo(db)),
		repositories.NewCourierRepo(db), repositories.NewDeliveryAssignmentRepo(db), repositories.NewDeliveryPayoutRepo(db), outboxRepo, time.Now)
	applyHandoverUC := shippingapp.NewApplyHandoverUseCase(db, repositories.NewHandoverRepo(db), handoverAssigner,
		shippingapp.NewFulfillmentOrderShipper(db, salesOrderRepo, updateSalesOrderUC))
	handoverConsumer := consumers.NewHandoverConfirmedConsumer(processedEventRepo, applyHandoverUC, js)
	if sub := subscribeConsumer(js, events.HandoverConfirmed.Subject, handoverConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, handoverConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// A new courier payment: its delivered orders are marked Completed
	// through the sales-order update use case (channel push and so on).
	completePayoutOrdersUC := appdeliveries.NewCompletePayoutOrdersUseCase(db, repositories.NewDeliveryPayoutRepo(db),
		appdeliveries.NewOrderCompleter(
			appoms.NewGetSalesOrderUseCase(db, salesOrderRepo, repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderPaymentRepo(db)),
			updateSalesOrderUC, time.Now))
	payoutCreatedConsumer := consumers.NewPayoutCreatedConsumer(processedEventRepo, completePayoutOrdersUC, js)
	if sub := subscribeConsumer(js, events.DeliveryPayoutCreated.Subject, payoutCreatedConsumer.Name(),
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, payoutCreatedConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	// Message Center automation engine -- one AutomationEngineConsumer
	// instance per known trigger subject (see
	// domain/messagecenter.KnownTriggerSubjects), each its own JetStream
	// subscription/durable/processed-events key, same
	// "independent consumer per subject" convention as every consumer
	// above, but sharing one handler implementation since the subject
	// itself is the variable part here (see AutomationEngineConsumer's own
	// doc comment). Email uses the same optional SMTP client as
	// cmd/api/main.go's storefront login emails -- unset SMTP_HOST means
	// every automation email silently no-ops (noop.Client) rather than the
	// scheduler failing to start.
	var automationEmailClient messaging.Client = noop.Client{}
	if cfg.SMTPHost != "" {
		automationEmailClient = smtp.NewClient(smtp.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
		})
	}
	// Every email the scheduler sends is saved in the tenant's
	// sent-message history (Message Center > Sent) before it goes.
	recordSentEmailUC := messagecenterapp.NewRecordSentEmailUseCase(db, repositories.NewSentEmailRepo(db), outboxRepo)
	jobRunners[schedulerDomain.JobPurgeSentMessages] = messagecenterapp.NewPurgeSentEmailsUseCase(db, repositories.NewSentEmailRepo(db),
		repositories.NewSentEmailSettingsRepo(db), outboxRepo, time.Now)
	evaluateAutomationRulesUC := messagecenterapp.NewEvaluateAutomationRulesUseCase(
		db, repositories.NewAutomationRuleRepo(db), repositories.NewMessageTemplateRepo(db),
		messagecenterapp.OrderSources{
			SalesOrders: salesOrderRepo, Origins: orderOrigins, LineItems: salesOrderLineItemRepo, Customers: customerRepo,
			Shipments: repositories.NewShipmentRepo(db), CarrierOverrides: repositories.NewShippingCarrierOverrideRepo(db),
			ProductNames: repositories.NewProductNameTranslationsRepo(db),
		},
		messagecenterapp.StoreSources{CompanyProfile: repositories.NewCompanyProfileRepo(db), Settings: settingsRepo},
		connRepo, evolutionapi.NewClientFactory(), cfg.IntegrationsEncryptionSecret,
		smtp.NewClientFactory(), automationEmailClient,
		notificationsapp.NewCategoryEmailRecipientsUseCase(db, repositories.NewNotificationPreferencesRepo(db)),
	).WithEmailHistory(recordSentEmailUC).
		// Emails to the customer ask for a read receipt, unless the shop
		// switched them off.
		WithReadReceipts(messagecenterapp.NewReadReceiptStamper(db, repositories.NewReadReceiptSettingsRepo(db))).
		// A refund packing told the customer about (#297) is not "under
		// review" for them too.
		WithSuppressor(events.PaymentRefundManualReviewRequired{}.EventName(),
			appoms.RefundsToldInPacking{Packing: repositories.NewPackingSessionRepo(db)}).
		// Nor is it told again once paid back (#342): one refund, one message.
		WithSuppressor(events.PaymentRefundIssued{}.EventName(),
			appoms.RefundsToldInPacking{Packing: repositories.NewPackingSessionRepo(db)}).
		// A refund's issued credit note goes with its email (#342).
		WithDocuments(events.PaymentRefundIssued{}.EventName(),
			appdocuments.NewRefundCreditNote(db, repositories.NewSalesOrderRefundRepo(db), documentsUC)).
		// Whether WooCommerce orders get the parcel messages (#343).
		WithTrackingSettings(repositories.NewTrackingSettingsRepo()).
		// The shop's colour and logo in the built-in emails (#387).
		WithEmailLook(repositories.NewEmailLookRepo())
	for _, subject := range mcDomain.KnownTriggerSubjects() {
		automationEngineConsumer := consumers.NewAutomationEngineConsumer(subject, processedEventRepo, evaluateAutomationRulesUC, js)
		// JetStream durable names may not contain "." (see nats.go's
		// checkConsumerName) -- subject itself keeps its dots (that's the
		// real NATS subject every event is published under), only the
		// durable name is sanitized.
		durable := "automation-engine-" + strings.ReplaceAll(subject, ".", "-")
		if sub := subscribeConsumer(js, subject, durable,
			consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, automationEngineConsumer.Handle); sub != nil {
			defer sub.Unsubscribe()
		}
	}

	// Email half of notifications (see DeliverNotificationUseCase): same
	// per-tenant email connection / platform SMTP fallback as automations.
	sendNotificationEmailUC := notificationsapp.NewSendNotificationEmailUseCase(
		db, connRepo, cfg.IntegrationsEncryptionSecret,
		messagecenterapp.NewRecordingEmailClientFactory(smtp.NewClientFactory(), recordSentEmailUC, mcDomain.SentEmailSourceNotification),
		messagecenterapp.NewRecordingEmailClient(automationEmailClient, recordSentEmailUC, mcDomain.SentEmailSourceNotification), cfg.FrontendBaseURL,
		settingsapp.NewGetTenantSettingsUseCase(db, settingsRepo),
		// The email is the shop's Message Center template (#409).
		emailcompose.New(db),
	)
	notificationEmailConsumer := consumers.NewNotificationEmailConsumer(processedEventRepo, sendNotificationEmailUC, js)
	if sub := subscribeConsumer(js, events.NotificationEmailRequested{}.EventName(), "notification-email-scheduler",
		consumers.MaxDeliverBeforeDeadLetter, consumers.BackoffSchedule, notificationEmailConsumer.Handle); sub != nil {
		defer sub.Unsubscribe()
	}

	rs := buildRunners(runnerDeps{
		OrdersImport:      ordersImportUC,
		ShipmentReconcile: shipmentReconcileUC,
		BolOrdersImport: channelsapp.NewImportBolOrdersUseCase(
			db, connRepo, bolinfra.NewClientFactory(), cfg.IntegrationsEncryptionSecret,
			salesOrderRepo, orderOrigins, salesOrderLineItemRepo, salesOrderLinkRepo, skuRepo,
			allocateStockUC, updateSalesOrderUC, repositories.NewOutboxRepository(db), lineVATCodes,
		),
		BolExport: channelsapp.NewRunScheduledBolExportUseCase(db, productRepo, salesChannelRepo, salesChannelOverrideRepo, pushBolUC),
		StockReconcile: channelsapp.NewReconcileWooStockUseCase(
			db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
			variantRepo, skuRepo, listingRepo, syncLogRepo, stockLevelUC, repositories.NewOutboxRepository(db),
		),
	})

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// A job can only be "running" while some scheduler process is actively
	// inside runImportJob. If the previous process died mid-run (crash,
	// redeploy) before reaching a terminal state, the row is stuck forever
	// — and since Create's double-job guard checks pending/running, that
	// permanently blocks any further import for the connection. Recover
	// once at startup, before polling begins.
	recoverOrphanedImportJobs(ctx, db, importJobRepo)
	recoverOrphanedDocumentParsingJobs(ctx, db, parsingJobRepo)
	recoverOrphanedReceivingParsingJobs(ctx, db, receivingJobRepo)

	assistantRequests, assistantMessages := repositories.NewAssistantRequestRepo(db), repositories.NewAssistantMessageRepo(db)
	processAssistantRequestUC := appassistant.NewProcessRequestUseCase(db, appassistant.ProcessDeps{
		Requests: assistantRequests, Messages: assistantMessages, Proposals: repositories.NewAssistantProposalRepo(db),
		Models: ai.NewAssistantModelResolver(db, aiConnRepo, cfg.IntegrationsEncryptionSecret),
		Tools:  assistanttools.ReadTools(db), Actions: assistanttools.ProposalActions(db, outboxRepo, cfg.IntegrationsEncryptionSecret),
		Outbox: outboxRepo, Now: time.Now,
	})
	waitMoneybirdImports := startMoneybirdImports(ctx, moneybirdImports, moneybirdImportPollInterval)
	go runAssistantWorker(ctx,
		appassistant.NewProcessDueRequestsUseCase(db, assistantRequests, processAssistantRequestUC, time.Now, assistantBatchSize),
		appassistant.NewRequeueStaleRequestsUseCase(db, assistantRequests, time.Now), assistantPollInterval)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	importJobTicker := time.NewTicker(importJobPollInterval)
	defer importJobTicker.Stop()
	documentParsingJobTicker := time.NewTicker(documentParsingJobPollInterval)
	defer documentParsingJobTicker.Stop()
	receivingParsingJobTicker := time.NewTicker(receivingParsingJobPollInterval)
	defer receivingParsingJobTicker.Stop()

	if missing := missingJobRunners(jobRunners, schedulerDomain.JobKeys()); len(missing) > 0 {
		log.Fatalf("scheduler: no runner registered for job(s) %v", missing)
	}
	recordSyncRunUC := channelsapp.NewRecordSyncRunUseCase(db, scheduleRepo, connRepo, outboxRepo, notifyUC)

	log.Println("scheduler started")
	for {
		select {
		case <-ctx.Done():
			log.Println("scheduler shutting down")
			if !waitMoneybirdImports(moneybirdImportShutdownGrace) {
				log.Println("moneybird import: still running at exit; it is taken up again later")
			}
			return
		case <-ticker.C:
			runDue(ctx, db, scheduleRepo, recordSyncRunUC, rs)
			runDueJobs(ctx, db, jobRepo, runJobNowUC)
		case <-importJobTicker.C:
			runPendingImportJobs(ctx, db, importJobRepo, runManualWooImportUC, notifyUC)
		case <-documentParsingJobTicker.C:
			runPendingDocumentParsingJobs(ctx, db, parsingJobRepo, runDocumentParsingJobUC, notifyUC)
		case <-receivingParsingJobTicker.C:
			runPendingReceivingParsingJobs(ctx, db, receivingJobRepo, runReceivingParsingJobUC, notifyUC)
		}
	}
}
