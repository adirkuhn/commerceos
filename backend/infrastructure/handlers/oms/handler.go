package oms

import (
	"context"

	invoiceshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/refundroutes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/woocommerce"
)

// ── Use-case interfaces (defined at point of use — ISP) ───────────────────────

type listSalesOrdersUC interface {
	Execute(ctx context.Context, in appoms.ListSalesOrdersInput) (*appoms.ListSalesOrdersResult, error)
}
type getSalesOrderUC interface {
	Execute(ctx context.Context, id string) (*appoms.GetSalesOrderResult, error)
}
type createSalesOrderUC interface {
	Execute(ctx context.Context, in appoms.CreateSalesOrderInput) (*appoms.CreateSalesOrderResult, error)
}
type updateSalesOrderUC interface {
	Execute(ctx context.Context, id string, in appoms.UpdateSalesOrderInput) (*omsDomain.SalesOrder, error)
}
type deleteSalesOrderUC interface {
	Execute(ctx context.Context, id string) error
}
type bulkUpdateSalesOrderStatusUC interface {
	Execute(ctx context.Context, in appoms.BulkUpdateSalesOrderStatusInput) (*appoms.BulkUpdateSalesOrderStatusResult, error)
}
type linkLineItemSKUUC interface {
	Execute(ctx context.Context, in appoms.LinkLineItemSKUInput) (*omsDomain.SalesOrder, error)
}
type retryStockDecrementUC interface {
	Execute(ctx context.Context, salesOrderID string) (*appoms.RetryStockDecrementResult, error)
}
type forceAcceptStockUC interface {
	Execute(ctx context.Context, salesOrderID string) (*appoms.ForceAcceptStockResult, error)
}
type addSalesOrderLineItemUC interface {
	Execute(ctx context.Context, in appoms.AddSalesOrderLineItemInput) (*omsDomain.SalesOrderLineItem, error)
}
type startOrResumePickingUC interface {
	Execute(ctx context.Context, salesOrderID string, actor omsDomain.LockActor) (*omsDomain.PickingSession, error)
}
type getPickingSessionUC interface {
	Execute(ctx context.Context, id string) (*appoms.PickingSessionDetail, error)
}
type touchPickingSessionUC interface {
	Execute(ctx context.Context, sessionID, userID string) error
}
type resetPickingSessionUC interface {
	Execute(ctx context.Context, sessionID string) (*omsDomain.PickingSession, error)
}
type scanPickItemUC interface {
	Execute(ctx context.Context, in appoms.ScanPickItemInput) (*appoms.ScanPickItemResult, error)
}
type substituteLineItemUC interface {
	Execute(ctx context.Context, in appoms.SubstituteLineItemInput) (*appoms.SubstituteLineItemResult, error)
}
type refundLineItemUC interface {
	Execute(ctx context.Context, in appoms.RefundLineItemInput) (*appoms.RefundLineItemResult, error)
}
type resolvePickScanCodeUC interface {
	Execute(ctx context.Context, sessionID, code string) (*appoms.ResolvedScanCode, error)
}
type deletePickScanUC interface {
	Execute(ctx context.Context, sessionID, scanID string) error
}
type pausePickingUC interface {
	Execute(ctx context.Context, id string) (*omsDomain.PickingSession, error)
}
type completePickingUC interface {
	Execute(ctx context.Context, in appoms.CompletePickingInput) (*appoms.CompletePickingResult, error)
}
type listSalesOrderActivitiesUC interface {
	Execute(ctx context.Context, salesOrderID string) ([]omsDomain.SalesOrderActivity, error)
}

type listSalesOrderLineChangesUC interface {
	Execute(ctx context.Context, salesOrderID string) ([]appoms.SalesOrderLineChange, error)
}

// Packing use-case interfaces live in packing_handler.go alongside the
// handler methods that use them (see that file's doc comment for why).

// ── Handler ───────────────────────────────────────────────────────────────────

type Handler struct {
	listSalesOrders            listSalesOrdersUC
	getSalesOrder              getSalesOrderUC
	createSalesOrder           createSalesOrderUC
	updateSalesOrder           updateSalesOrderUC
	deleteSalesOrder           deleteSalesOrderUC
	editSalesOrder             editSalesOrderUC
	linkLineItemSKU            linkLineItemSKUUC
	retryStockDecrement        retryStockDecrementUC
	forceAcceptStock           forceAcceptStockUC
	addSalesOrderLineItem      addSalesOrderLineItemUC
	startOrResumePicking       startOrResumePickingUC
	getPickingSession          getPickingSessionUC
	touchPickingSession        touchPickingSessionUC
	resetPickingSession        resetPickingSessionUC
	scanPickItem               scanPickItemUC
	substituteLineItem         substituteLineItemUC
	refundLineItem             refundLineItemUC
	resolvePickScanCode        resolvePickScanCodeUC
	deletePickScan             deletePickScanUC
	pausePicking               pausePickingUC
	completePicking            completePickingUC
	bulkUpdateSalesOrderStatus bulkUpdateSalesOrderStatusUC
	listSalesOrderActivities   listSalesOrderActivitiesUC
	listSalesOrderLineChanges  listSalesOrderLineChangesUC

	startOrResumePacking startOrResumePackingUC
	getPackingSession    getPackingSessionUC
	touchPackingSession  touchPackingSessionUC
	resetPackingSession  resetPackingSessionUC
	scanPackItem         scanPackItemUC
	deletePackScan       deletePackScanUC
	completePacking      completePackingUC

	buildPickList    buildPickListUC
	listPackingQueue listPackingQueueUC
	markOrderPicked  markOrderPickedUC

	resolvePackScanCode resolvePickScanCodeUC
	locks               SessionLockUseCases
	listPickingQueue    listPickingQueueUC
	packedOrders        listPackedOrdersUC

	origins salesOrderOriginLister
	charges salesOrderChargeLister
	drafts  orderDraftsUC
	// documents prints and sends order confirmations.
	documents        orderDocumentsUC
	orderBulk        orderBulkUC
	layout           orderLayoutUC
	sender           orderSenderUC
	markPaid         MarkPaidUC
	refunds          RefundsUC
	refundDispatch   RefundDispatchUC
	refundsToPay     RefundsToPayUC
	refundSettings   RefundSettingsUC
	wooRefundMethods WooRefundMethodsUC
	paymentRemoval   PaymentRemovalUC
	// usedShippingMethods lists the methods the shop's orders came in with.
	usedShippingMethods UsedShippingMethodsUC
	// packingMessage previews and sends again the packing changes message.
	packingMessage PackingMessageUCs
}

func NewHandler(
	listSalesOrders listSalesOrdersUC, getSalesOrder getSalesOrderUC, createSalesOrder createSalesOrderUC,
	updateSalesOrder updateSalesOrderUC, deleteSalesOrder deleteSalesOrderUC, linkLineItemSKU linkLineItemSKUUC,
	retryStockDecrement retryStockDecrementUC, forceAcceptStock forceAcceptStockUC,
	addSalesOrderLineItem addSalesOrderLineItemUC, startOrResumePicking startOrResumePickingUC,
	getPickingSession getPickingSessionUC, touchPickingSession touchPickingSessionUC, resetPickingSession resetPickingSessionUC,
	scanPickItem scanPickItemUC, substituteLineItem substituteLineItemUC,
	refundLineItem refundLineItemUC,
	resolvePickScanCode resolvePickScanCodeUC,
	deletePickScan deletePickScanUC, pausePicking pausePickingUC, completePicking completePickingUC,
	bulkUpdateSalesOrderStatus bulkUpdateSalesOrderStatusUC,
	listSalesOrderActivities listSalesOrderActivitiesUC,
	startOrResumePacking startOrResumePackingUC, getPackingSession getPackingSessionUC,
	touchPackingSession touchPackingSessionUC, resetPackingSession resetPackingSessionUC,
	scanPackItem scanPackItemUC, deletePackScan deletePackScanUC, completePacking completePackingUC,
	buildPickList buildPickListUC, listPackingQueue listPackingQueueUC, markOrderPicked markOrderPickedUC,
	resolvePackScanCode resolvePickScanCodeUC, locks SessionLockUseCases, listPickingQueue listPickingQueueUC,
	listSalesOrderLineChanges listSalesOrderLineChangesUC,
) *Handler {
	return &Handler{
		listSalesOrders: listSalesOrders, getSalesOrder: getSalesOrder,
		createSalesOrder: createSalesOrder, updateSalesOrder: updateSalesOrder, deleteSalesOrder: deleteSalesOrder,
		linkLineItemSKU: linkLineItemSKU, retryStockDecrement: retryStockDecrement, forceAcceptStock: forceAcceptStock,
		addSalesOrderLineItem: addSalesOrderLineItem, startOrResumePicking: startOrResumePicking,
		getPickingSession: getPickingSession, touchPickingSession: touchPickingSession, resetPickingSession: resetPickingSession,
		scanPickItem: scanPickItem, substituteLineItem: substituteLineItem,
		refundLineItem:      refundLineItem,
		resolvePickScanCode: resolvePickScanCode,
		deletePickScan:      deletePickScan, pausePicking: pausePicking, completePicking: completePicking,
		bulkUpdateSalesOrderStatus: bulkUpdateSalesOrderStatus,
		listSalesOrderActivities:   listSalesOrderActivities,
		startOrResumePacking:       startOrResumePacking, getPackingSession: getPackingSession,
		touchPackingSession: touchPackingSession, resetPackingSession: resetPackingSession,
		scanPackItem: scanPackItem, deletePackScan: deletePackScan, completePacking: completePacking,
		buildPickList: buildPickList, listPackingQueue: listPackingQueue, markOrderPicked: markOrderPicked,
		resolvePackScanCode: resolvePackScanCode, locks: locks, listPickingQueue: listPickingQueue,
		listSalesOrderLineChanges: listSalesOrderLineChanges,
	}
}

var _ genoms.ServerInterface = (*Handler)(nil)

// costLedgerRecorderAdapter bridges application/inventory's local
// costLedgerRecorder interface to application/pms's real
// RecordCostLedgerMovementUseCase -- lives in the composition root because
// application/pms already imports application/inventory (see
// application/pms/recalculate_cost_prices.go's doc comment), so the
// reverse import would cycle. Duplicated per handler package, same
// reasoning as infrastructure/handlers/inventory's own copy.
type costLedgerRecorderAdapter struct {
	uc *apppms.RecordCostLedgerMovementUseCase
}

func (a costLedgerRecorderAdapter) Execute(ctx context.Context, in appinventory.CostLedgerMovementInput) error {
	return a.uc.Execute(ctx, apppms.RecordCostLedgerMovementInput{
		SKUID: in.SKUID, QuantityDelta: in.QuantityDelta,
		SourceType:    pmsDomain.SKUCostPriceLedgerSourceType(in.SourceType),
		ReferenceType: in.ReferenceType, ReferenceID: in.ReferenceID, OccurredAt: in.OccurredAt,
	})
}

// NewUpdateSalesOrderUseCase builds UpdateSalesOrderUseCase with its full
// production dependency graph (stock allocation, stock movements with cost
// ledger, outbox) -- for any module that edits orders, so the graph lives
// in one place.
func NewUpdateSalesOrderUseCase(db *gorm.DB) *appoms.UpdateSalesOrderUseCase {
	skuRepo := repositories.NewSKURepo(db)
	movementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	costLedgerRecorder := costLedgerRecorderAdapter{uc: apppms.NewRecordCostLedgerMovementUseCase(
		db, skuRepo, repositories.NewSKUCostPriceLedgerRepo(db), appinventory.NewListBatchesUseCase(db, batchRepo, movementRepo, repositories.NewWarehouseRepo(db)),
	)}
	return appoms.NewUpdateSalesOrderUseCase(
		db, repositories.NewSalesOrderRepo(db), appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), repositories.NewSalesOrderLineItemRepo(db), repositories.NewSalesOrderLineItemStockMovementRepo(db), skuRepo,
		appinventory.NewAllocateSaleStockUseCase(db, movementRepo, batchRepo, outboxRepo),
		appinventory.NewRecordStockMovementUseCase(db, movementRepo, outboxRepo, costLedgerRecorder),
		outboxRepo,
	)
}

// Register is the production wiring. Callers mount rg under the normal
// human-JWT-authenticated /api/v1 group -- this is staff creating/editing
// sales orders from the admin UI. The POS's own push path
// (ReceivePOSSalesOrderUseCase) is separate, under api/pos, authenticated
// by the POS's lm2 license instead -- see api/oms/generate.go's doc comment.
// NewCreateSalesOrderUseCase is the production CreateSalesOrderUseCase --
// also used by the quotes module to turn a quote into an order.
func NewCreateSalesOrderUseCase(db *gorm.DB, outboxRepo outbox.Repository) *appoms.CreateSalesOrderUseCase {
	return appoms.NewCreateSalesOrderUseCase(db, repositories.NewSalesOrderRepo(db), appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), repositories.NewSalesOrderLineItemRepo(db),
		repositories.NewSalesOrderLineItemStockMovementRepo(db), repositories.NewSKURepo(db),
		appinventory.NewAllocateSaleStockUseCase(db, repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db), outboxRepo), outboxRepo, NewSalesLineCodes(db)).
		WithNumbers(repositories.NewSalesOrderNumberRepo(db)).WithDrafts(repositories.NewOrderDraftRepo(db))
}

// NewSalesLineCodes codes the lines of an order made or changed here the
// way a channel's are; a line no code fits is a posting problem.
func NewSalesLineCodes(db *gorm.DB) *apptax.SalesLineCodes {
	return apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db),
		apposting.NewOrderProblems(repositories.NewPostingRepo(db), repositories.NewOutboxRepository(db), nil))
}

func Register(rg gin.IRouter, db *gorm.DB, encryptionSecret string, documents orderDocumentsUC) {
	salesOrderRepo := repositories.NewSalesOrderRepo(db)
	// Frozen orders (cold-chain categories, Deliveries settings) get their
	// own picking/packing queue view.
	ownDelivery := appshipping.NewMappedOwnDeliveryMethods(db, repositories.NewMethodMappingRepo(db), repositories.NewShippingPreferencesRepo(db))
	lineItemRepo := repositories.NewSalesOrderLineItemRepo(db)
	linkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)
	movementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	skuRepo := repositories.NewSKURepo(db)
	warehouseRepo := repositories.NewWarehouseRepo(db)
	costLedgerRecorder := costLedgerRecorderAdapter{uc: apppms.NewRecordCostLedgerMovementUseCase(
		db, skuRepo, repositories.NewSKUCostPriceLedgerRepo(db), appinventory.NewListBatchesUseCase(db, batchRepo, movementRepo, warehouseRepo),
	)}
	recordMovement := appinventory.NewRecordStockMovementUseCase(db, movementRepo, outboxRepo, costLedgerRecorder)
	allocateStock := appinventory.NewAllocateSaleStockUseCase(db, movementRepo, batchRepo, outboxRepo)

	pickingSessionRepo := repositories.NewPickingSessionRepo(db)
	pickScanRepo := repositories.NewPickScanRepo(db)
	barcodeAliasRepo := repositories.NewBarcodeAliasRepo(db)
	scaleCodeAliasRepo := repositories.NewScaleCodeAliasRepo(db)
	variantRepo := repositories.NewVariantRepo(db)
	productRepo := repositories.NewProductRepo(db)
	addLineItem := appoms.NewAddSalesOrderLineItemUseCase(db, salesOrderRepo, lineItemRepo, skuRepo,
		appoms.NewShopLinePricer(repositories.NewTenantSettingsRepo(db), apptax.NewTaxRateResolver(repositories.NewVATCodeRepo(db))), outboxRepo, NewSalesLineCodes(db))
	updateSalesOrder := NewUpdateSalesOrderUseCase(db)

	packingSessionRepo := repositories.NewPackingSessionRepo(db)
	packScanRepo := repositories.NewPackScanRepo(db)

	permissionRepo := repositories.NewGroupPermissionRepo(db)

	refundRoutes := refundroutes.New(db, encryptionSecret, woocommerce.NewFactory())
	refundRepo := repositories.NewSalesOrderRefundRepo(db)
	refundSettingsRepo := repositories.NewAutoRefundSettingsRepo(db)
	refundRouting := appoms.RefundRouting{Routes: refundRoutes, Settings: refundSettingsRepo}
	// allocateStock/recordMovement's roles swap here vs. their names --
	// allocateStock (AllocateSaleStockUseCase) is the recordSaleMovementUC
	// param, recordMovement (RecordStockMovementUseCase) the movementReverser.
	orderChangeApplier := appoms.NewOrderChangeApplier(db, salesOrderRepo, lineItemRepo, linkRepo, addLineItem, allocateStock, recordMovement, allocateStock, skuRepo, outboxRepo, refundRouting, refundRepo)

	skuNames := appoms.SKUNames{SKUs: skuRepo, Variants: variantRepo, Products: productRepo}
	packingMessage := appoms.CustomerMessageDeps{
		Sessions: packingSessionRepo, Origins: appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), Names: skuNames, Prices: addLineItem,
	}

	h := NewHandler(
		appoms.NewListSalesOrdersUseCase(db, salesOrderRepo, repositories.NewTenantSettingsRepo(db)),
		appoms.NewGetSalesOrderUseCase(db, salesOrderRepo, lineItemRepo, repositories.NewSalesOrderPaymentRepo(db)).WithBatches(linkRepo).WithUnfinishedPacking(packingSessionRepo, packScanRepo),
		NewCreateSalesOrderUseCase(db, outboxRepo),
		updateSalesOrder,
		appoms.NewDeleteSalesOrderUseCase(db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), lineItemRepo, linkRepo, recordMovement, outboxRepo),
		appoms.NewLinkLineItemSKUUseCase(db, salesOrderRepo, lineItemRepo, skuRepo, outboxRepo),
		appoms.NewRetryStockDecrementUseCase(db, salesOrderRepo, lineItemRepo, linkRepo, skuRepo, allocateStock, outboxRepo),
		appoms.NewForceAcceptStockUseCase(db, salesOrderRepo, lineItemRepo, linkRepo, skuRepo, allocateStock, outboxRepo),
		addLineItem,
		appoms.NewStartOrResumePickingUseCase(db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), pickingSessionRepo, packingSessionRepo, packScanRepo, outboxRepo),
		appoms.NewGetPickingSessionUseCase(db, pickingSessionRepo, lineItemRepo, pickScanRepo, skuRepo, variantRepo),
		appoms.NewTouchPickingSessionUseCase(db, pickingSessionRepo),
		appoms.NewResetPickingSessionUseCase(db, pickingSessionRepo, pickScanRepo, outboxRepo),
		appoms.NewScanPickItemUseCase(db, pickingSessionRepo, pickScanRepo, lineItemRepo, salesOrderRepo, skuRepo, barcodeAliasRepo, scaleCodeAliasRepo, variantRepo, productRepo, outboxRepo),
		appoms.NewSubstituteLineItemUseCase(db, packingSessionRepo, packScanRepo, lineItemRepo, outboxRepo),
		appoms.NewRefundLineItemUseCase(db, packingSessionRepo, packScanRepo, lineItemRepo, permissionRepo, outboxRepo),
		appoms.NewResolvePickScanCodeUseCase(db, pickingSessionRepo, lineItemRepo, skuRepo, barcodeAliasRepo, scaleCodeAliasRepo, variantRepo, productRepo),
		appoms.NewDeletePickScanUseCase(db, pickingSessionRepo, pickScanRepo, outboxRepo),
		appoms.NewPausePickingUseCase(db, pickingSessionRepo, outboxRepo),
		// allocateStock/recordMovement's roles swap here vs. their names --
		// allocateStock (AllocateSaleStockUseCase) is the recordSaleMovementUC
		// param, recordMovement (RecordStockMovementUseCase) is the
		// movementReverser param. Same swap UpdateSalesOrderUseCase's own
		// wiring above already has -- see CompletePickingUseCase's doc.
		appoms.NewCompletePickingUseCase(db, pickingSessionRepo, salesOrderRepo, lineItemRepo, linkRepo, pickScanRepo, addLineItem, allocateStock, recordMovement, allocateStock, skuRepo, outboxRepo, refundRouting, refundRepo),
		appoms.NewBulkUpdateSalesOrderStatusUseCase(updateSalesOrder),
		appoms.NewListSalesOrderActivitiesUseCase(db, repositories.NewSalesOrderActivityRepo(db)),
		appoms.NewStartOrResumePackingUseCase(db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), packingSessionRepo, pickingSessionRepo, pickScanRepo, outboxRepo).WithPackScans(packScanRepo),
		appoms.NewGetPackingSessionUseCase(db, packingSessionRepo, lineItemRepo, packScanRepo, skuRepo, variantRepo, skuRepo),
		appoms.NewTouchPackingSessionUseCase(db, packingSessionRepo),
		appoms.NewResetPackingSessionUseCase(db, packingSessionRepo, packScanRepo, outboxRepo),
		appoms.NewScanPackItemUseCase(db, packingSessionRepo, packScanRepo, lineItemRepo, skuRepo, barcodeAliasRepo, scaleCodeAliasRepo, variantRepo, productRepo, outboxRepo),
		appoms.NewDeletePackScanUseCase(db, packingSessionRepo, packScanRepo, outboxRepo),
		appoms.NewCompletePackingUseCase(db, packingSessionRepo, salesOrderRepo, lineItemRepo, packScanRepo, orderChangeApplier, outboxRepo).
			WithCustomerMessage(packingMessage),
		appoms.NewBuildPickListUseCase(db, salesOrderRepo, lineItemRepo),
		appoms.NewListPackingQueueUseCase(db, salesOrderRepo, pickingSessionRepo, packingSessionRepo, packScanRepo).WithOwnDelivery(ownDelivery),
		appoms.NewMarkOrderPickedUseCase(db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), packingSessionRepo, packScanRepo, pickingSessionRepo, pickScanRepo, repositories.NewSalesOrderActivityRepo(db), outboxRepo),
		appoms.NewResolvePackScanCodeUseCase(db, packingSessionRepo, lineItemRepo, skuRepo, barcodeAliasRepo, scaleCodeAliasRepo, variantRepo, productRepo),
		SessionLockUseCases{
			ReleasePacking:  appoms.NewReleasePackingSessionLockUseCase(db, packingSessionRepo),
			ReleasePicking:  appoms.NewReleasePickingSessionLockUseCase(db, pickingSessionRepo),
			TakeOverPacking: appoms.NewTakeOverPackingSessionUseCase(db, packingSessionRepo),
			TakeOverPicking: appoms.NewTakeOverPickingSessionUseCase(db, pickingSessionRepo),
		},
		appoms.NewListPickingQueueUseCase(db, salesOrderRepo, pickingSessionRepo, packingSessionRepo, packScanRepo).WithOwnDelivery(ownDelivery),
		appoms.NewListSalesOrderLineChangesUseCase(db, appoms.LineChangeSources{Packing: packScanRepo, Picking: pickScanRepo},
			lineItemRepo, skuRepo, variantRepo, productRepo),
	).WithOrigins(appintegrations.NewListSalesOrderOriginsUseCase(db, repositories.NewSalesOrderOriginRepo(db))).
		WithCharges(appoms.NewListSalesOrderChargeTotalsUseCase(db, lineItemRepo)).
		WithPackedOrders(appoms.NewListPackedOrdersUseCase(db, salesOrderRepo, repositories.NewTenantSettingsRepo(db),
			packedLabelsFromShipping{appshipping.NewOrderLabelsUseCase(db, repositories.NewShipmentRepo(db))}).WithOwnDelivery(ownDelivery)).WithEditSalesOrder(appoms.NewEditSalesOrderUseCase(db, salesOrderRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), lineItemRepo, linkRepo, skuRepo, allocateStock, recordMovement,
		pickingSessionRepo, packingSessionRepo, outboxRepo, NewSalesLineCodes(db))).WithDrafts(appoms.NewOrderDraftsUseCase(db, repositories.NewOrderDraftRepo(db))).
		WithDocuments(documents).
		WithLayout(appoms.NewSetOrderLayoutUseCase(db, salesOrderRepo, outboxRepo)).
		WithSender(appoms.NewSetOrderSenderUseCase(db, salesOrderRepo, outboxRepo, appsenders.NewChecker(repositories.NewSenderIdentityRepo(db)))).
		WithMarkPaid(appoms.NewSalesOrderPaymentUseCase(db, salesOrderRepo, updateSalesOrder, repositories.NewSalesOrderActivityRepo(db), outboxRepo)).
		WithRefunds(appoms.NewSalesOrderRefundsUseCase(db, salesOrderRepo, refundRepo, repositories.NewSalesOrderActivityRepo(db), outboxRepo)).
		WithRefundDispatch(appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
			DB: db, Refunds: refundRepo, Orders: salesOrderRepo, LineItems: lineItemRepo, Outbox: outboxRepo, Routes: refundRoutes,
		})).
		WithRefundsToPay(appoms.NewListRefundsToPayUseCase(db, repositories.NewRefundsToPayRepo(db))).
		WithRefundSettings(appoms.NewAutoRefundSettingsUseCase(db, refundSettingsRepo, outboxRepo)).
		WithWooRefundMethods(appoms.NewWooRefundMethodsUseCase(db, repositories.NewWooRefundMethodRepo(db), outboxRepo)).
		WithPaymentRemoval(invoiceshandler.PaymentRemoval(db, outboxRepo, invoiceshandler.NewService(db, outboxRepo))).
		WithUsedShippingMethods(appoms.NewListUsedShippingMethodsUseCase(db, salesOrderRepo)).
		WithPackingMessage(PackingMessageUCs{
			Preview: appoms.NewPreviewPackingCustomerMessageUseCase(db, packingSessionRepo, salesOrderRepo, lineItemRepo, packScanRepo,
				packingMessage, newMessageCenterPreviewer(db)),
			Resend: appoms.NewSendPackingCustomerMessageAgainUseCase(db, packingSessionRepo, salesOrderRepo, lineItemRepo, packScanRepo, skuNames, outboxRepo).WithPrices(addLineItem),
		})
	genoms.RegisterHandlers(rg, h)
}
