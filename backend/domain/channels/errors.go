package channels

import (
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrListingNotFound = errs.New("CHANNEL_LISTING_NOT_FOUND", "product channel listing not found")
	// ErrInvalidPaymentConnection guards SetSalesChannelPaymentMethodUseCase:
	// a channel's PaymentConnectionID must reference a connection whose
	// Provider is a payment integration (Stripe/Revolut) and whose Status
	// is Connected -- never a disconnected or non-payment connection.
	ErrInvalidPaymentConnection = errs.New("CHANNEL_PAYMENT_CONNECTION_INVALID", "payment_connection_id must reference a connected payment integration")
	// ErrCannotPushVariableProduct guards push/sync: every Variant being
	// pushed (the product's only Variant, for a single-SKU product, or
	// each one, for a multi-variant product in either Woo push mode) must
	// resolve to exactly one sellable SKU. A Variant with zero or 2+ SKUs
	// has no single price/stock source of truth to push.
	ErrCannotPushVariableProduct = errs.New("PUSH_VARIANT_NEEDS_ONE_SKU", "every variant must have exactly one SKU to be pushed to a channel")
	// ErrCannotPushBulkPoolSKU guards push/sync: a bulk pool (unit_type=
	// kilo) SKU is never itself sellable -- it's an internal weight ledger
	// (see pms.SKU.UnitType/PortionedFromSKUID), so it's always excluded
	// from what gets pushed. Returned only when EVERY variant being
	// pushed turns out to be a bulk pool, leaving nothing sellable.
	ErrCannotPushBulkPoolSKU = errs.New("PUSH_NO_SELLABLE_VARIANT", "product has no sellable (non-bulk-pool) variant to push to a channel")
	ErrInvalidSyncEntityType = errs.New("SYNC_ENTITY_TYPE_INVALID", "invalid sync entity type")
	ErrInvalidSyncDirection  = errs.New("SYNC_DIRECTION_INVALID", "invalid sync direction")
	ErrInvalidSyncInterval   = errs.New("SYNC_INTERVAL_INVALID", "sync interval must be a positive number of minutes")
	// ErrCannotEnableUnrunnableEntity guards SyncSchedule: categories is a
	// schema-legal entity type (so the schedule grid can show it as
	// "coming soon") but has no sync use case wired to run it yet, and
	// orders/export specifically (this codebase only ever imports Woo
	// orders, never pushes CommerceOS-created ones back) -- a schedule for
	// either can be saved only disabled.
	ErrCannotEnableUnrunnableEntity = errs.New("SYNC_ENTITY_NOT_SCHEDULABLE", "this entity type does not support scheduled sync yet")
	// ErrDefaultWarehouseRequired guards the order import schedules (Woo
	// orders, orders reconciliation, Bol orders): imported orders allocate
	// stock from a warehouse. The code keeps its historical name.
	ErrDefaultWarehouseRequired = errs.New("SYNC_STOCK_IMPORT_NEEDS_WAREHOUSE", "default warehouse is required to enable a scheduled order import")
	// ErrImportJobAlreadyActive guards manual import: at most one
	// pending/running ImportJob per connection — returned both by the
	// proactive check and as the mapped form of the DB's unique-index
	// backstop if two requests race.
	ErrImportJobAlreadyActive = errs.New("IMPORT_ALREADY_RUNNING", "an import is already running for this connection")
	ErrImportJobNotFound      = errs.New("IMPORT_JOB_NOT_FOUND", "import job not found")
	ErrSyncScheduleNotFound   = errs.New("SYNC_SCHEDULE_NOT_FOUND", "sync schedule not found")
	ErrSyncLogNotFound        = errs.New("SYNC_LOG_NOT_FOUND", "sync log entry not found")
	// ErrSyncLogHasNoListing guards Retry: a log entry whose listing was
	// since deleted (see SyncLogEntry.ListingID's doc) has nothing left to
	// retry against.
	ErrSyncLogHasNoListing  = errs.New("SYNC_LOG_HAS_NO_LISTING", "sync log entry's listing no longer exists")
	ErrSalesChannelNotFound = errs.New("SALES_CHANNEL_NOT_FOUND", "sales channel not found")
	// ErrOrderChannelUnresolved: a shop order (Woo, Bol) whose origin names
	// no connection or shop order id -- returned so the push is retried and
	// dead-lettered, never silently skipped (COM-15).
	ErrOrderChannelUnresolved = errs.New("ORDER_CHANNEL_UNRESOLVED", "the order has no integration to send to")
	ErrInvalidChannelType     = errs.New("SALES_CHANNEL_TYPE_INVALID", "invalid sales channel type")
	ErrInvalidEnrollmentMode  = errs.New("SALES_CHANNEL_ENROLLMENT_MODE_INVALID", "invalid enrollment mode")
	// ErrInvalidPriceAdjustment guards SalesChannel.PriceAdjustmentBasisPoints
	// against an out-of-range value -- 0-10000 (0%-100% discount) is the
	// only valid range.
	ErrInvalidPriceAdjustment = errs.New("SALES_CHANNEL_PRICE_ADJUSTMENT_INVALID", "price adjustment must be between 0 and 10000 basis points")
	// ErrInvalidQuantityBreak guards SalesChannel.QuantityBreaks: every
	// MinQuantity must be positive, every DiscountBasisPoints 0-10000, and
	// no two breaks may share the same MinQuantity (which one would even
	// apply is undefined otherwise).
	ErrInvalidQuantityBreak = errs.New("SALES_CHANNEL_QUANTITY_BREAK_INVALID", "each quantity break needs a positive, unique minimum quantity and a discount between 0 and 10000 basis points")
	// ErrConnectionRequired guards a channel type where
	// ChannelType.RequiresConnection() is true (every type implemented
	// today) against being created/updated with no ConnectionID.
	ErrConnectionRequired = errs.New("SALES_CHANNEL_CONNECTION_REQUIRED", "a connection is required for this channel type")
	// ErrEnrollmentCategoryRequired/ErrEnrollmentTagRequired guard
	// EnrollmentModeCategory/EnrollmentModeTag against being set with no
	// category/tag to match against.
	ErrEnrollmentCategoryRequired   = errs.New("SALES_CHANNEL_ENROLLMENT_CATEGORY_REQUIRED", "a category is required for category-based enrollment")
	ErrEnrollmentTagRequired        = errs.New("SALES_CHANNEL_ENROLLMENT_TAG_REQUIRED", "a tag is required for tag-based enrollment")
	ErrExternalCategoryLinkNotFound = errs.New("EXTERNAL_CATEGORY_LINK_NOT_FOUND", "external category link not found")
	// ErrBolMissingEAN guards PushProductToBolUseCase: Bol requires an EAN
	// on every offer (pms.SKU.Barcode, or BolProductOverride.EANOverride)
	// -- there's no "unknown EAN" path for an offer that has no EAN at
	// all, only for one whose EAN isn't yet in Bol's catalog.
	ErrBolMissingEAN = errs.New("BOL_MISSING_EAN", "product's SKU has no barcode/EAN set, required to push to Bol")
	// ErrBolInvalidEAN: the barcode (or EAN override) can't be turned into
	// the 13-digit EAN Bol requires -- wrong length, a non-digit or a wrong
	// check digit (see pms.ToGTIN13). Caught before calling Bol, which would
	// only answer a bare 400.
	ErrBolInvalidEAN = errs.New("BOL_INVALID_EAN", "product's barcode/EAN is not a valid 13-digit EAN (a 12-digit UPC is accepted), required by Bol")
	// ErrBolOfferEANChanged: the product's EAN is no longer the EAN its
	// linked Bol offer was made for (ProductChannelListing.BolOfferEANChanged).
	// Bol never changes an offer's EAN, so nothing is pushed to that offer;
	// the detail names both EANs ("from A to B").
	ErrBolOfferEANChanged = errs.NewWithCause("BOL_OFFER_EAN_CHANGED", "the EAN changed and a Bol offer cannot change EAN, so nothing was sent to the linked offer")
	// ErrBolOfferLinkedElsewhere: Bol's offer for this product's EAN is
	// already linked to another listing (another product, or another
	// variant) on the same connection -- one offer can feed only one
	// listing. The detail names the other product.
	ErrBolOfferLinkedElsewhere = errs.NewWithCause("BOL_OFFER_LINKED_ELSEWHERE", "the Bol offer for this EAN is linked to another product")
	// ErrBolOfferEANMismatch: an offer can only be linked to (or moved to)
	// a product variant carrying the EAN the offer was made for; the
	// detail names both EANs.
	ErrBolOfferEANMismatch = errs.NewWithCause("BOL_OFFER_EAN_MISMATCH", "the Bol offer belongs to another EAN than this product")
	// ErrBolOfferEANNotChanged: a new offer is only made for a listing
	// whose product's EAN changed -- otherwise its offer is still right.
	ErrBolOfferEANNotChanged = errs.New("BOL_OFFER_EAN_NOT_CHANGED", "the product's EAN did not change, so its Bol offer is still the right one")
	// ErrBolOfferRequestFailed wraps a Bol call of a Bol offer action
	// (read, search, set stock, delete) that failed -- Bol's own reason is
	// the detail. 502: it is Bol that did not answer as asked.
	ErrBolOfferRequestFailed = errs.NewWithCause("BOL_OFFER_REQUEST_FAILED", "the request to Bol failed")
	// ErrListingNotBol: a Bol offer action was asked for a listing of
	// another channel.
	ErrListingNotBol = errs.New("CHANNEL_LISTING_NOT_BOL", "this listing is not a Bol offer")
	// ErrInvalidBolOfferRemoval: what to do with an offer on Bol must be
	// zero_stock, delete or keep (see BolOfferRemoval).
	ErrInvalidBolOfferRemoval = errs.New("BOL_OFFER_REMOVAL_INVALID", "choose to set the offer's stock to 0, delete it or keep it")
	// ErrBolInvalidBundleTiers guards saving a product's Bol bulk prices
	// (see ValidateBolBundleTiers); the detail names the tier.
	ErrBolInvalidBundleTiers = errs.NewWithCause("BOL_BUNDLE_TIERS_INVALID", "Bol bulk prices allow at most 3 tiers, quantities from 2 to 24 in increasing order, prices between 1.00 and 9999.00, each lower than the tier before")
	// ErrBolBundlePriceStep: a resolved Bol price level is not lower than
	// the level before it (see ResolveBolPrices).
	ErrBolBundlePriceStep = errs.NewWithCause("BOL_BUNDLE_PRICE_STEP", "each Bol bulk price must be lower than the price before it")
	// ErrBolPriceOutOfRange: a resolved Bol unit price is outside Bol's
	// 1.00-9999.00 limits.
	ErrBolPriceOutOfRange = errs.NewWithCause("BOL_PRICE_OUT_OF_RANGE", "Bol prices must be between 1.00 and 9999.00")
	// ErrBolFeeTooHigh: with this fee percentage no price leaves the
	// regular price (see BolBreakEvenPrice).
	ErrBolFeeTooHigh = errs.New("BOL_FEE_TOO_HIGH", "Bol's fee is too high to reach the regular price at any price")
	// ErrBolCommissionRequestFailed wraps a live call to Bol's Commissions
	// API that failed (network error, non-2xx, auth failure) -- mapped to
	// 502 UPSTREAM_ERROR, same treatment as
	// integrationsDomain.ErrWooRequestFailed, since it's Bol's API that's
	// unavailable, not a client mistake.
	ErrBolCommissionRequestFailed = errs.NewWithCause("BOL_COMMISSION_REQUEST_FAILED", "failed to fetch commission from Bol")
	// ErrChannelTypeConnectionMismatch guards Create/UpdateSalesChannelUseCase:
	// a channel's Type must match its Connection's actual Provider -- a
	// SalesChannel pointed at a Bol connection but typed 'woocommerce' (or
	// vice versa) silently never matches in EnrollProductInChannelsUseCase/
	// RunScheduledBolExportUseCase's `ch.Type == ChannelTypeBol` checks,
	// which is exactly how this went unnoticed: the channel looked
	// correctly configured in the UI (right name, right connection) but
	// its Type was wrong.
	ErrChannelTypeConnectionMismatch = errs.New("CHANNEL_TYPE_CONNECTION_MISMATCH", "channel type does not match the connection's provider")
	// ErrProductAlreadyLinkedToConnection guards LinkExistingWooProductUseCase
	// -- the manual "this CommerceOS product is actually this Woo product"
	// admin action refuses to run against a product that already has a
	// product_channel_listings row for the given connection, since that
	// would create a second, conflicting row nothing else expects to see
	// (see the table's own doc: only (connection_id, external_id) is
	// actually unique at the DB level -- app logic is what prevents two
	// rows for the same product+connection otherwise).
	ErrProductAlreadyLinkedToConnection = errs.New("PRODUCT_ALREADY_LINKED_TO_CONNECTION", "this product already has a listing for this connection")
	// ErrProductNotSyncable guards every initial channel push (Woo and Bol):
	// a Draft/Archived product must never be created on an external store.
	// An already-linked product leaving Active is handled differently -- see
	// pms.Product.IsSyncableToChannels and
	// application/channels.SyncProductToChannelsUseCase's gating, not this
	// error.
	ErrProductNotSyncable = errs.New("PRODUCT_NOT_SYNCABLE", "product is not active, cannot push to a sales channel")
	// ErrInvalidCurrencyCode guards SalesChannel.CurrencyCode against a
	// malformed value -- "" (meaning "use the tenant's default currency")
	// is always valid; a non-empty value must pass fx.ValidCurrencyCode.
	ErrInvalidCurrencyCode = errs.New("SALES_CHANNEL_CURRENCY_INVALID", "currency code must be 3 uppercase letters")
	// ErrChannelCurrencyRequiresRate guards CreateSalesChannelUseCase: a
	// non-default CurrencyCode needs a fx.ExchangeRate already configured
	// for it, since that's the fallback every SKU/coupon without an
	// explicit override in that currency will be priced through.
	ErrChannelCurrencyRequiresRate = errs.New("CHANNEL_CURRENCY_REQUIRES_RATE", "no exchange rate is configured for this currency yet")
)
