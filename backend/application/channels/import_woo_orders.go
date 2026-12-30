package channels

import (
	"context"
	"fmt"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"strconv"
	"time"

	"gorm.io/gorm"

	invapp "github.com/adirkuhn/commerceos/application/inventory"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// maxOrderImportPages is higher than maxImportPages (products): an active
// store accumulates orders indefinitely, where the product catalog is
// comparatively bounded. At 50/page this is 250,000 orders per run --
// generous enough that hitting it on a real store's first (ModifiedAfter
// nil) full import should be rare, but Execute still reports it via
// result.Errors rather than silently stopping if it ever does.
const maxOrderImportPages = 5000

// ImportWooOrdersInput drives both the "full import" and "incremental
// check" runs off the same use case -- see ModifiedAfter.
type ImportWooOrdersInput struct {
	ConnectionID string
	// DefaultWarehouseID: Woo has no warehouse concept -- every synced
	// order (and the stock movements it produces) is attributed here,
	// same convention as ImportWooProductsInput/ImportWooStockLevelsInput.
	DefaultWarehouseID string
	// ModifiedAfter nil means a full scan of every order on every page --
	// used for a schedule's first-ever run (nothing synced yet, so
	// there's no cursor to be incremental from) and can be forced again
	// any time as a reconciliation pass. Non-nil filters to orders Woo
	// reports modified since that instant, the cheap steady-state path.
	ModifiedAfter *time.Time
	// SkipStockMovements, when true, still creates every order and its
	// line items exactly as normal but never decrements inventory for
	// them, even for a status that would otherwise reduce stock -- used
	// by the one-time bootstrap that runs orders import right after a
	// connection's very first products import: that import already set
	// each SKU's stock to Woo's current, already-net-of-these-orders
	// quantity, so decrementing again here would double-count.
	SkipStockMovements bool
	// vatNumberMetaKeys are the connection's order meta keys for the
	// buyer's VAT number, set from the connection itself by Execute and
	// ExecuteOne -- never by a caller.
	vatNumberMetaKeys []string
}

type ImportOrdersResult struct {
	Created   int
	Updated   int
	Unchanged int
	Errors    []string
	// LastModifiedAt is the latest date_modified_gmt seen across every
	// order Woo returned this run (regardless of whether that specific
	// order imported successfully) -- nil if no orders were returned at
	// all. cmd/scheduler uses this, not its own wall-clock time.Now(), to
	// advance the next run's ModifiedAfter cursor: tying the cursor to
	// Woo's own clock instead of the poller's avoids a whole class of
	// missed-order bug from clock skew/replication lag between this
	// process and the Woo server (a wall-clock cursor can march past an
	// order whose write to Woo's DB simply hadn't finished/replicated
	// yet at the moment the wall clock ticked past it).
	LastModifiedAt *time.Time
}

// updateSalesOrderUC is application/oms's UpdateSalesOrderUseCase,
// narrowed to point of use (ISP) -- reused rather than reimplemented so a
// Woo status change decrements/restocks through the exact same
// SalesOrderStatus.ReducesStock/.Restocks logic a staff-made edit would.
type updateSalesOrderUC interface {
	Execute(ctx context.Context, id string, in appoms.UpdateSalesOrderInput) (*omsDomain.SalesOrder, error)
}

// ImportWooOrdersUseCase pulls orders from a WooCommerce store into
// domain/oms.SalesOrder. Idempotent per Woo order via
// the order's origin (connection + Woo order id, see findImportedOrder) --
// an order not seen before is created (with its own stock decrement, same
// two-phase composition as CreateSalesOrderUseCase/
// ReceivePOSSalesOrderUseCase: header+lines in one transaction, stock
// movements as separate calls after it commits, never nested); an order
// already known whose status changed is routed through
// UpdateSalesOrderUseCase so the stock transition logic isn't duplicated;
// unchanged orders are a no-op. One order's failure is recorded on the
// result and never aborts the rest of the run -- same tolerance as
// products import.
// saleStockAllocator is *inventory.AllocateSaleStockUseCase, narrowed to
// point of use (ISP) -- picks real batches (FEFO, then FIFO, then the
// general ledger) for a Woo order's decrement instead of only ever checking
// the general ledger, splitting across batches when one alone doesn't cover
// a line item's quantity.
type saleStockAllocator interface {
	Execute(ctx context.Context, in invapp.AllocateSaleStockInput) ([]invDomain.StockMovement, error)
}

type ImportWooOrdersUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	wooFactory       integrationsDomain.WooClientFactory
	encryptionSecret string
	salesOrderRepo   omsDomain.SalesOrderRepository
	origins          orderOrigins
	lineItemRepo     omsDomain.SalesOrderLineItemRepository
	linkRepo         omsDomain.SalesOrderLineItemStockMovementRepository
	skuRepo          pmsDomain.SKURepository
	customerRepo     customersDomain.CustomerRepository
	allocateStock    saleStockAllocator
	updateOrder      updateSalesOrderUC
	outbox           eventrecord.Enqueuer
	vatCodes         lineVATCodes
	emailLock        CustomerEmailLock
	parties          PartyFinder
}

// WithParties links an order's buyer that is a customer already here,
// from another source, instead of creating it again.
func (uc *ImportWooOrdersUseCase) WithParties(f PartyFinder) *ImportWooOrdersUseCase {
	uc.parties = f
	return uc
}

// CustomerEmailLock makes concurrent imports of one buyer take turns: held
// by the caller's transaction until it ends.
type CustomerEmailLock interface {
	LockEmail(ctx context.Context, email string) error
}

// WithCustomerEmailLock makes a guest's order wait its turn on the buyer's
// email before the customer lookup (see resolveOrCreateCustomer).
func (uc *ImportWooOrdersUseCase) WithCustomerEmailLock(l CustomerEmailLock) *ImportWooOrdersUseCase {
	uc.emailLock = l
	return uc
}

func NewImportWooOrdersUseCase(
	db *gorm.DB,
	connRepo integrationsDomain.ConnectionRepository,
	wooFactory integrationsDomain.WooClientFactory,
	encryptionSecret string,
	salesOrderRepo omsDomain.SalesOrderRepository,
	origins orderOrigins,
	lineItemRepo omsDomain.SalesOrderLineItemRepository,
	linkRepo omsDomain.SalesOrderLineItemStockMovementRepository,
	skuRepo pmsDomain.SKURepository,
	customerRepo customersDomain.CustomerRepository,
	allocateStock saleStockAllocator,
	updateOrder updateSalesOrderUC,
	outbox eventrecord.Enqueuer,
	vatCodes lineVATCodes,
) *ImportWooOrdersUseCase {
	return &ImportWooOrdersUseCase{
		db: db, connRepo: connRepo, wooFactory: wooFactory, encryptionSecret: encryptionSecret,
		salesOrderRepo: salesOrderRepo, origins: origins, lineItemRepo: lineItemRepo, linkRepo: linkRepo,
		skuRepo: skuRepo, customerRepo: customerRepo, allocateStock: allocateStock, updateOrder: updateOrder,
		outbox: outbox, vatCodes: vatCodes,
	}
}

func (uc *ImportWooOrdersUseCase) Execute(ctx context.Context, in ImportWooOrdersInput) (*ImportOrdersResult, error) {
	client, conn, err := uc.connect(ctx, in.ConnectionID)
	if err != nil {
		return nil, err
	}
	in.vatNumberMetaKeys = conn.VATNumberMetaKeys()

	result := ImportOrdersResult{}
	for page := 1; page <= maxOrderImportPages; page++ {
		orders, err := client.ListOrders(ctx, page, 50, in.ModifiedAfter)
		if err != nil {
			// A transient Woo/network failure mid-run must not turn into a
			// hard error here -- the caller (cmd/scheduler) only advances
			// this schedule's incremental cursor (LastRunAt) on a
			// "success" status, specifically so a run that didn't reach
			// every page gets retried from the same window next time
			// instead of silently skipping whatever was never fetched.
			// Returning the partial result (with everything imported so
			// far still counted) rather than discarding it via a hard
			// error keeps that already-real progress visible in this
			// run's report.
			result.Errors = append(result.Errors, fmt.Sprintf("page %d: %v", page, fmt.Errorf("%w: %w", integrationsDomain.ErrWooRequestFailed, err)))
			return &result, nil
		}
		if len(orders) == 0 {
			return &result, nil
		}
		for _, wo := range orders {
			if t, err := parseWooGMTTime(wo.DateModified); err == nil {
				if result.LastModifiedAt == nil || t.After(*result.LastModifiedAt) {
					result.LastModifiedAt = &t
				}
			}
			uc.importOne(ctx, in, completeWooOrder(ctx, client, wo), &result)
		}
	}
	result.Errors = append(result.Errors, fmt.Sprintf("reached the %d-page import cap -- some orders may not have been imported this run", maxOrderImportPages))
	return &result, nil
}

// connect decrypts the connection's stored secret and builds a WooClient
// for it -- shared by Execute and ExecuteOne so the two never drift.
// Returns the Connection too since ExecuteOne needs its DefaultWarehouseID.
func (uc *ImportWooOrdersUseCase) connect(ctx context.Context, connectionID string) (integrationsDomain.WooClient, *integrationsDomain.Connection, error) {
	var conn integrationsDomain.Connection
	var secret string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		conn = *existing
		secret, err = crypto.Decrypt(uc.encryptionSecret, conn.ConsumerSecretEncrypted)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("importWooOrders: %w", err)
	}

	client, err := uc.wooFactory.NewClient(conn.StoreURL.String(), conn.ConsumerKey, secret)
	if err != nil {
		return nil, nil, fmt.Errorf("importWooOrders: %w: %w", integrationsDomain.ErrWooRequestFailed, err)
	}
	return client, &conn, nil
}

// FetchWooOrderInput drives ExecuteOne -- the manual "fetch this specific
// known order" admin action (see FetchWooOrderResult).
type FetchWooOrderInput struct {
	ConnectionID       string
	ExternalOrderID    string // the order's own Woo ID/number, as shown in the Woo admin
	DefaultWarehouseID string
}

// FetchWooOrderResult mirrors ImportOrdersResult's Created/Updated/
// Unchanged/Errors shape, narrowed to the one order ExecuteOne fetched.
type FetchWooOrderResult struct {
	ExternalOrderID string
	// SalesOrderID is "" only when Errors is non-empty -- every other
	// outcome (created, updated, or already unchanged) resolves to a real
	// CommerceOS sales order id.
	SalesOrderID string
	Created      bool
	Updated      bool
	Unchanged    bool
	Errors       []string
}

// ExecuteOne fetches exactly one order by its Woo order ID and runs it
// through the same import/update logic Execute's page loop uses (importOne/
// createOne) -- the manual counterpart to the scheduled incremental sync,
// for backfilling one specific known-missing order on demand rather than
// waiting for (or in place of) the next scheduled run.
func (uc *ImportWooOrdersUseCase) ExecuteOne(ctx context.Context, in FetchWooOrderInput) (*FetchWooOrderResult, error) {
	client, conn, err := uc.connect(ctx, in.ConnectionID)
	if err != nil {
		return nil, err
	}

	wo, err := client.GetOrder(ctx, in.ExternalOrderID)
	if err != nil {
		return nil, fmt.Errorf("importWooOrders: %w: %w", integrationsDomain.ErrWooRequestFailed, err)
	}

	return uc.importFetched(ctx, conn, client, in.DefaultWarehouseID, *wo), nil
}

// importFetched imports wo, an order just read from the connection's shop,
// as Execute's loop would -- shared by ExecuteOne and ExecuteByNumber.
func (uc *ImportWooOrdersUseCase) importFetched(ctx context.Context, conn *integrationsDomain.Connection, client integrationsDomain.WooClient, warehouseID string, wo integrationsDomain.WooOrder) *FetchWooOrderResult {
	// The warehouse falls back to the connection's own configured
	// default -- unlike a scheduled sync (always driven by a SyncSchedule
	// row that requires one), a one-order fetch may have no such row.
	if warehouseID == "" && conn.DefaultWarehouseID != nil {
		warehouseID = *conn.DefaultWarehouseID
	}
	externalOrderID := strconv.Itoa(wo.ID)

	importResult := ImportOrdersResult{}
	uc.importOne(ctx, ImportWooOrdersInput{
		ConnectionID: conn.ID, DefaultWarehouseID: warehouseID, vatNumberMetaKeys: conn.VATNumberMetaKeys(),
	}, completeWooOrder(ctx, client, wo), &importResult)

	result := &FetchWooOrderResult{
		ExternalOrderID: externalOrderID,
		Created:         importResult.Created > 0,
		Updated:         importResult.Updated > 0,
		Unchanged:       importResult.Unchanged > 0,
		Errors:          importResult.Errors,
	}
	if len(result.Errors) == 0 {
		err := tenant.WithTenant(context.WithoutCancel(ctx), uc.db, func(ctx context.Context) error {
			so, err := findImportedOrder(ctx, uc.origins, uc.salesOrderRepo, integrationsDomain.OriginWooCommerce, conn.ID, externalOrderID)
			if err != nil {
				return err
			}
			if so != nil {
				result.SalesOrderID = so.ID
			}
			return nil
		})
		if err != nil {
			result.Errors = append(result.Errors, err.Error())
		}
	}
	return result
}

func (uc *ImportWooOrdersUseCase) importOne(ctx context.Context, in ImportWooOrdersInput, wo integrationsDomain.WooOrder, result *ImportOrdersResult) {
	// Once the shop has answered, the order is imported whole: a caller
	// that stops waiting (a request that ended, #384) must not leave it
	// saved without its stock, which nothing would take later.
	ctx = context.WithoutCancel(ctx)
	externalOrderID := strconv.Itoa(wo.ID)
	status := omsDomain.SalesOrderStatus(wo.Status)

	var existing *omsDomain.SalesOrder
	var customerID *string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		existing, err = findImportedOrder(ctx, uc.origins, uc.salesOrderRepo, integrationsDomain.OriginWooCommerce, in.ConnectionID, externalOrderID)
		if err != nil {
			return err
		}
		// Only resolve/create a customer when there's actually a link to
		// attach -- a brand new order, or an existing one that was never
		// linked on first import (backfilled here on re-poll, see
		// resolveOrCreateCustomer's doc). An already-linked existing order
		// needs no lookup at all, so a routine re-poll of a fully-synced
		// store doesn't pay for one on every single order every time.
		if existing == nil || existing.CustomerID == nil {
			customerID, err = uc.resolveOrCreateCustomer(ctx, wo, integrationsDomain.WooVATNumber(wo.MetaData, in.vatNumberMetaKeys))
		}
		return err
	})
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("woo order %s: %v", externalOrderID, err))
		return
	}

	if existing != nil {
		uc.routeToExisting(ctx, existing, wo, in.vatNumberMetaKeys, externalOrderID, status, customerID, result)
		return
	}

	uc.createOne(ctx, in, wo, externalOrderID, status, customerID, result)
}

// routeToExisting sends an already-known order through UpdateSalesOrderUseCase
// rather than duplicate its stock/status transition logic here -- shared by
// importOne's normal path and createOne's create-race fallback below.
//
// Beyond Status, it also re-syncs Billing/Shipping/CustomerNote against
// Woo's current data on every pass (not just the first import): a Woo order
// can be corrected after the fact (address/name typo fixed, admin edit) with
// its status never changing, and before this fix that correction was
// silently discarded forever -- routeToExisting only ever looked at Status,
// so a same-status re-poll was a pure no-op that left the stale first-import
// snapshot in place. Only fields that actually differ are included in the
// UpdateSalesOrderInput (nil otherwise), both to avoid needless writes and,
// for Status specifically, to avoid re-triggering UpdateSalesOrderUseCase's
// stock-transition logic when the status itself hasn't moved.
func (uc *ImportWooOrdersUseCase) routeToExisting(ctx context.Context, existing *omsDomain.SalesOrder, wo integrationsDomain.WooOrder, vatNumberMetaKeys []string, externalOrderID string, status omsDomain.SalesOrderStatus, customerID *string, result *ImportOrdersResult) {
	in := appoms.UpdateSalesOrderInput{}
	// Woo can be stale (missed pushes) or echo our own Shipped->on-hold push;
	// the domain rule decides whether its status may replace ours.
	if existing.Status.AcceptsChannelStatus(status) {
		in.Status = &status
	}
	if billing := wooBillingToOMS(wo, vatNumberMetaKeys); existing.Billing != billing {
		in.Billing = &billing
	}
	if shipping := wooAddressToOMS(wo.Shipping); existing.Shipping != shipping {
		in.Shipping = &shipping
	}
	if existing.CustomerNote != wo.CustomerNote {
		note := wo.CustomerNote
		in.CustomerNote = &note
	}
	// The customer may choose another language for their order in the
	// shop after it was placed (#386); a missing or unknown one says
	// nothing and changes nothing.
	if lang := integrationsDomain.WooOrderLanguage(wo.MetaData); lang != "" && lang != existing.Language {
		in.Language = &lang
	}
	// Backfill a link this order never got on first import (see
	// resolveOrCreateCustomer's doc) -- never overwrites an existing link.
	if existing.CustomerID == nil && customerID != nil {
		in.CustomerID = customerID
	}
	paymentChanged := applyWooPaymentChanges(*existing, wo, &in)
	shippingChanged := applyWooShippingChanges(*existing, wo, externalOrderID, &in)

	if in.Status == nil && in.Billing == nil && in.Shipping == nil && in.CustomerNote == nil && in.Language == nil && in.CustomerID == nil && !paymentChanged && !shippingChanged {
		result.Unchanged++
		return
	}
	if _, err := uc.updateOrder.Execute(ctx, existing.ID, in); err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("woo order %s: update: %v", externalOrderID, err))
		return
	}
	result.Updated++
	// The order's billing details (its VAT number among them) or its
	// customer arrived just now: the customer may take the VAT number.
	if in.Billing != nil || in.CustomerID != nil {
		owner := existing.CustomerID
		if owner == nil {
			owner = in.CustomerID
		}
		billing := wooBillingToOMS(wo, vatNumberMetaKeys)
		if owner == nil || billing.VATNumber == "" {
			return
		}
		if err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
			return uc.copyVATNumberToCustomer(ctx, existing.ID, owner, billing)
		}); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("woo order %s: customer VAT number: %v", externalOrderID, err))
		}
	}
}

// findExisting is findImportedOrder wrapped in its own tenant.WithTenant
// call -- used by createOne's create-race fallback, outside the (already
// failed and rolled back) transaction that attempted the original Create.
func (uc *ImportWooOrdersUseCase) findExisting(ctx context.Context, connectionID, externalOrderID string) (*omsDomain.SalesOrder, error) {
	var existing *omsDomain.SalesOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		existing, err = findImportedOrder(ctx, uc.origins, uc.salesOrderRepo, integrationsDomain.OriginWooCommerce, connectionID, externalOrderID)
		return err
	})
	return existing, err
}

// parseWooGMTTime parses Woo's *_gmt date format ("2006-01-02T15:04:05",
// no offset -- see WooOrder's doc comment). Empty string errors, same as
// an unparseable value -- callers treat both as "no value".
func parseWooGMTTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("parseWooGMTTime: empty")
	}
	return time.Parse("2006-01-02T15:04:05", s)
}
