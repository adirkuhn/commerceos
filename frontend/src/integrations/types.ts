export interface WooTaxClass {
  slug: string
  label: string
}

export interface WooCategory {
  external_id: string
  name: string
  slug: string
}

export interface ExternalCategoryLink {
  id: string
  connection_id: string
  provider: string
  external_id: string
  category_id: string
  created_at: string
  updated_at: string
}

export interface Connection {
  id: string
  provider: string
  store_url: string
  status: 'connected' | 'error'
  default_currency?: string | null
  default_warehouse_id?: string | null
  bol_economic_operator_id?: string | null
  bol_delivery_code?: string | null
  // What one parcel costs; automatic Bol prices add it on top of the
  // regular price. Bol connections only.
  bol_shipping_cost_minor_units?: number
  whatsapp_test_mode_enabled?: boolean
  whatsapp_test_phone_e164?: string | null
  // The shop's own WhatsApp number, for customers' confirmation links (#344).
  whatsapp_shop_phone_e164?: string | null
  // A gateway admin key is stored; the key itself never comes back (#368).
  whatsapp_gateway_admin_key_set?: boolean
  whatsapp_ai_parsing_enabled?: boolean
  // The bot that answers customer messages; off by default (#379).
  whatsapp_assistant_enabled?: boolean
  whatsapp_instance_name?: string | null
  // The order meta keys the WooCommerce order sync reads the buyer's VAT
  // number from: the connection's own, else the defaults. WooCommerce only.
  woo_vat_number_meta_keys?: string[]
  created_at: string
}

export interface CatalogEntry {
  provider: string
  name: string
}

export interface StartWooConnectResponse {
  authorize_url: string
}

// One variant's own Bol values, on top of the product's BolProductOverride;
// a null field follows the product.
export interface BolVariantOverride {
  variant_id: string
  connection_id: string
  ean_override?: string | null
  name_override?: string | null
  custom_price_minor_units?: number | null
  reference_override?: string | null
}

export interface BolProductOverride {
  product_id: string
  connection_id: string
  ean_override?: string | null
  gpc_code?: string | null
  condition_category: 'NEW' | 'SECONDHAND' | 'REFURBISHED'
  fulfilment_method: 'FBR' | 'FBB' | 'SHIPPING_VIA_BOL' | 'BOL_DELIVERY_PROMISE'
  commission_override_basis_points?: number | null
  reference_override?: string | null
  custom_price_minor_units?: number | null
  // Bol-only product title override -- falls back to the product's real
  // name when unset. Never synced to any other channel.
  name_override?: string | null
  bundle_pricing_enabled: boolean
  bundle_tiers: BolBundleTier[]
}

// One Bol bulk price level: from `quantity` units on, each costs
// unit_price_minor_units; null = automatic.
export interface BolBundleTier {
  quantity: number
  unit_price_minor_units?: number | null
}

// Unsaved Bol price settings sent to the pricing preview.
export interface BolPricingDraft {
  custom_price_minor_units: number | null
  bundle_pricing_enabled: boolean
  bundle_tiers: BolBundleTier[]
  commission_override_basis_points: number | null
}

export interface BolPricingLevel {
  quantity: number
  unit_price_minor_units: number
  auto: boolean
  fee_fixed_minor_units: number
  fee_percent_basis_points: number
  product_vat_minor_units: number
  bol_fee_incl_vat_minor_units: number
  shipping_share_minor_units: number
  // What one unit leaves after VAT, Bol's fee and shipping.
  net_minor_units: number
  // What one unit leaves in the webshop -- the target.
  regular_net_minor_units: number
  below_regular: boolean
  profit_minor_units?: number | null
  // For all of the level's units (its minimum quantity) in one parcel.
  total_price_minor_units: number
  total_net_minor_units: number
  total_profit_minor_units?: number | null
}

export interface BolPricingPreview {
  ean: string
  regular_price_minor_units: number
  cost_price_minor_units?: number | null
  product_vat_basis_points: number
  shipping_minor_units: number
  levels: BolPricingLevel[]
}

// Product-content fields Bol's Product Content API needs to move a
// listing from "Onvoldoende" (insufficient) to "Compleet" -- field list
// extracted directly from Bol's own product-content page. Deliberately
// excludes category/GPC code, tracked separately on BolProductOverride.
export interface BolProductContent {
  product_id: string
  connection_id: string
  manufacturer_contact?: string | null
  manufacturer_address?: string | null
  manufacturer_name?: string | null
  shelf_life_closed?: string | null
  shelf_life_after_opening?: string | null
  ingredients?: string | null
  content_amount?: string | null
  content_unit?: string | null
  country_of_origin?: string | null
  substance?: string | null
  instruction_language?: string | null
  packaging_language?: string | null
  items_per_package?: number | null
  package_insert_url?: string | null
  is_gift?: boolean | null
  dermatologically_tested?: boolean | null
  hazard_statements?: string | null
  skin_type?: string | null
  hypoallergenic?: boolean | null
  contains_zinc_oxide?: boolean | null
  content_per_dispenser_amount?: string | null
  content_per_dispenser_unit?: string | null
  brand?: string | null
  fragrance_free?: boolean | null
  ph_neutral?: boolean | null
  cooling_effect?: boolean | null
  package_width_mm?: number | null
  package_height_mm?: number | null
  package_length_mm?: number | null
  package_weight_g?: number | null
  precaution_statements?: string | null
  precautions?: string | null
  warnings?: string | null
  video_url?: string | null
}

export interface BolCommission {
  ean: string
  fixed_amount: number
  percentage: number
  // True when this came from the merchant's own commission_override_basis_points
  // instead of a live call to Bol's Commissions API.
  overridden: boolean
}

export type ImportJobStatus = 'pending' | 'running' | 'completed' | 'failed'

// The import endpoint enqueues a background job and returns immediately
// instead of blocking on the full sync (which can take minutes for a real
// catalog) — see cmd/scheduler for the worker that actually runs it, and
// the notification center for how progress/completion is surfaced.
export interface ImportJob {
  id: string
  connection_id: string
  status: ImportJobStatus
  imported: number
  already_linked: number
  skipped_type: number
  errors: string[]
  error_message: string
  created_at: string
  started_at?: string | null
  finished_at?: string | null
}

export interface DeleteAllImportedProductsResult {
  deleted_sales_orders: number
  deleted_products: number
  deleted_categories: number
  errors: string[]
}

// One batch of POST .../backfill-order-payments (api/orderpayments).
export interface BackfillWooOrderPaymentsResult {
  checked: number
  updated: number
  errors: string[]
  // Pass back to continue; null once every order has been checked.
  next_cursor: string | null
}

export interface FetchWooOrderResult {
  external_order_id: string
  sales_order_id?: string | null
  created: boolean
  updated: boolean
  unchanged: boolean
  errors: string[]
}

export type SyncEntityType =
  | 'orders' | 'categories' | 'orders_reconciliation' | 'shipment_reconciliation'
  | 'bol_orders' | 'bol_products' | 'bol_stock' | 'stock_reconciliation'
export type SyncDirection = 'import' | 'export'

export interface SyncSchedule {
  entity_type: SyncEntityType
  direction: SyncDirection
  enabled: boolean
  interval_minutes: number
  default_warehouse_id?: string | null
  default_currency?: string | null
  last_run_at?: string | null
  last_run_status: '' | 'success' | 'error'
  last_run_error: string
}

// missing: the channel no longer has the product (e.g. deleted in Woo) --
// re-created when the sales channel still allows it, else left marked.
export type ProductChannelListingSyncStatus = 'pending' | 'synced' | 'error' | 'missing'

export interface ProductChannelListing {
  id: string
  product_id: string
  connection_id: string
  provider: string
  external_id: string
  // variant_id is null for the product-level row (a flat single-SKU
  // product, or the parent of a Woo variable product) -- set to a
  // specific Variant's id for a per-variant row (separate-products mode,
  // or a variation nested under the parent in variations mode, see
  // is_variation).
  variant_id?: string | null
  is_variation?: boolean
  sync_status: ProductChannelListingSyncStatus
  last_synced_at?: string | null
  // Bol's own reason(s) the offer isn't for sale (checked after every
  // push) -- empty/absent means for sale (or not a Bol listing / never
  // checked). Distinct from sync_status: a push can be sync_status
  // "synced" (it genuinely succeeded) while Bol still won't list the
  // offer for sale.
  not_for_sale_note?: string
  // Why the last push of this listing failed; empty after a good one.
  last_sync_error?: string
  // The EAN the channel's record was made for (Bol: an offer belongs to
  // one EAN for good). Empty when not known yet.
  external_ean?: string
  created_at: string
  updated_at: string
}

export type SyncLogDirection = 'push' | 'import'
export type SyncLogStatus = 'success' | 'error'

export interface FieldChange {
  from: string
  to: string
}

export interface SyncLogEntry {
  id: string
  listing_id: string
  product_id: string
  connection_id: string
  provider: string
  external_id: string
  direction: SyncLogDirection
  status: SyncLogStatus
  error_message: string
  fields: Record<string, string>
  changes: Record<string, FieldChange>
  synced_at: string
  // Set once staff acknowledge this failure from the "needs attention"
  // view without retrying it.
  dismissed_at?: string | null
  // Only populated by listAllSyncLogs (the tenant-wide history list) — the
  // per-listing endpoint's caller already knows the product.
  product_name?: string
  store_url?: string
}

export type AIProvider = 'openai' | 'anthropic' | 'gemini' | 'ollama' | 'nvidia'

// One of the tenant's ordered AI connections; the key itself never comes
// back, has_api_key says whether one is stored.
export interface AIConnection {
  id: string
  provider: AIProvider
  position: number
  label: string
  enabled: boolean
  has_api_key: boolean
  base_url?: string | null
  model?: string | null
  fallback_models?: string | null
  status: 'connected' | 'error'
  created_at: string
}

export type ChannelType = 'woocommerce' | 'bol' | 'internal' | 'whatsapp'
export type EnrollmentMode = 'all' | 'category' | 'tag' | 'manual'
// headless: REST-only shopper API, the merchant brings their own frontend.
// theme: CommerceOS also hosts a storefront from the channel's live theme.
// Only 'internal' channels may use 'theme'.
export type StorefrontMode = 'headless' | 'theme'

/** Language a channel's storefront speaks to shoppers (backend domain/locale). */
export type StorefrontLocale = 'en' | 'pt-BR' | 'nl'

export interface SalesChannel {
  id: string
  name: string
  type: ChannelType
  connection_id?: string | null
  enrollment_mode: EnrollmentMode
  enrollment_category_id?: string | null
  enrollment_tag?: string | null
  // Which connected payment integration (Stripe/Revolut) this channel
  // generates a payment link through -- null means disabled. Only
  // meaningful for type 'whatsapp'/'internal' today.
  payment_connection_id?: string | null
  // Discount off list price applied to every SKU shown/sold through this
  // channel, in basis points (e.g. 2000 = 20% off). Null means no
  // adjustment. Only meaningful for type 'internal' today.
  price_adjustment_basis_points?: number | null
  // Additional per-line-quantity discount tiers on top of
  // price_adjustment_basis_points -- "buy N+ of one SKU, get this bigger
  // discount instead of the channel's flat rate." Only meaningful for
  // type 'internal' today.
  quantity_breaks?: QuantityBreak[]
  // This channel's fixed selling currency -- "" (or omitted) means "use
  // the tenant's default currency". Set once at creation, never
  // changeable afterward.
  currency_code?: string
  // Warehouse a checkout through this channel decrements stock from and
  // attributes its SalesOrder to (sales_orders.warehouse_id is a NOT NULL
  // FK) -- required before an 'internal' or 'whatsapp' channel can
  // actually process an order; unlike currency_code, changeable after
  // creation. Distinct from Connection.default_warehouse_id, which routes
  // a WooCommerce/Bol *import*'s stock sync instead.
  default_warehouse_id?: string | null
  storefront_mode?: StorefrontMode
  storefront_locale?: StorefrontLocale
  // Every language the storefront offers, the default first.
  storefront_locales?: StorefrontLocale[]
  // Headless internal channels: page that completes shopper sign-in.
  sign_in_url?: string | null
  // Internal channels: the shipping price shoppers see includes VAT.
  shipping_includes_vat?: boolean
  active: boolean
  created_at: string
  updated_at: string
}

export interface QuantityBreak {
  min_quantity: number
  discount_basis_points: number
}

export interface SalesChannelProduct {
  id: string
  name: string
  slug: string
  category_id?: string | null
  tags?: string[]
}

export interface SalesChannelProductEnrollment {
  product: SalesChannelProduct
  enrolled: boolean
}

export type WebhookFallbackStatus = 'pending_republish' | 'republished' | 'abandoned'

// A webhook ReceiveWebhookUseCase (backend) couldn't hand off to JetStream
// after 3 in-request publish retries -- saved here instead of lost. See
// backend/domain/webhooks.FallbackEvent.
export interface WebhookFallbackEvent {
  id: string
  provider: string
  event_id: string
  status: WebhookFallbackStatus
  received_at: string
}

export interface WebhookSecretResult {
  connection_id: string
  webhook_secret: string
}

// A tenant-configured fan-out rule -- "also POST every provider/topic
// webhook to target_url". Topic '' matches every event for provider. See
// backend/domain/webhooks.ForwardRule.
export interface WebhookForwardRule {
  id: string
  provider: string
  topic: string
  target_url: string
  active: boolean
  created_at: string
}

export type WebhookForwardDeliveryStatus = 'pending' | 'delivered' | 'failed'

// A webhook subscription actually registered AT the provider (WooCommerce
// or MyParcel) for this connection -- distinct from WebhookForwardRule,
// which is CommerceOS's own fan-out configuration on top of an event once
// received. See backend/domain/integrations.ProviderWebhook.
export interface ProviderWebhook {
  id: string
  provider: string
  topic: string
  delivery_url: string
  status: string
  // Only set by listAllProviderWebhooks (the tenant-wide aggregate read) --
  // empty on the single-connection listProviderWebhooks response, which
  // already has connectionId in scope via its own request.
  connection_id?: string
  store_label?: string
}

// One attempt to relay a received webhook to one ForwardRule's target_url
// -- the delivery log. See backend/domain/webhooks.ForwardDelivery.
export interface WebhookForwardDelivery {
  id: string
  rule_id: string
  provider: string
  topic: string
  target_url: string
  status: WebhookForwardDeliveryStatus
  attempts: number
  last_error: string
  next_attempt_at: string
  delivered_at: string | null
  created_at: string
}

// One inbound webhook this tenant received -- the cold-path landing record.
// See backend/domain/webhooks.WebhookEvent.
export interface WebhookEvent {
  id: string
  provider: string
  topic: string
  event_id: string
  payload: unknown
  received_at: string
  processed_at: string
  // "received" is the normal terminal state for most events (no per-topic
  // dispatch handler exists for their provider/topic) -- only
  // "processed"/"failed" mean a dispatch handler (myparcel's
  // shipment_status_change today) actually ran.
  status: 'received' | 'processed' | 'failed'
  dispatch_error: string
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}

// How one sellable variant of a product stands with its Bol offer.
export type BolOfferLinkState = 'not_linked' | 'linked' | 'ean_changed' | 'linked_elsewhere'

export interface BolOfferProductRef {
  product_id: string
  product_name: string
}

export interface BolOfferHolder extends BolOfferProductRef {
  listing_id: string
  offer_id: string
}

export interface BolOfferLink {
  variant_id?: string | null
  sku_code: string
  // The EAN a push sends now; empty when the SKU has none Bol accepts.
  ean: string
  state: BolOfferLinkState
  listing?: ProductChannelListing | null
  // linked_elsewhere: the product whose listing holds the offer for ean.
  held_by?: BolOfferHolder | null
  // ean_changed: the other products carrying the EAN of the linked offer.
  offer_ean_products: BolOfferProductRef[]
  last_push?: SyncLogEntry | null
}

// What happens on Bol to an offer a listing lets go of.
export type BolOfferRemoval = 'zero_stock' | 'delete' | 'keep'

// The push run after a Bol offer action; push_error is set when it failed
// (the action itself stands).
export interface BolOfferActionResult {
  push_error?: { code: string; message: string; detail?: string } | null
}

// An offer as Bol has it now.
export interface BolLiveOffer {
  offer_id: string
  ean: string
  reference: string
  stock_amount: number
  prices: { quantity: number; unit_price: number }[]
  on_hold: boolean
}

export interface BolOfferSearchMatch {
  offer: BolLiveOffer
  // The product the offer is linked to here, if any.
  linked_to?: BolOfferHolder | null
}

// The WhatsApp connection's real state, read from its gateway (#368).
export type WhatsAppLinkState = 'linked' | 'waiting_qr' | 'unlinked' | 'wrong_key' | 'unreachable'

export interface WhatsAppLink {
  state: WhatsAppLinkState
  reason?: string
  linked_phone_e164?: string | null
  saved_phone_e164?: string | null
  can_fill: boolean
  number_differs: boolean
  admin_key_set: boolean
  admin_key_refused: boolean
}
