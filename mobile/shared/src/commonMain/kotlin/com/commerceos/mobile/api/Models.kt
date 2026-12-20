package com.commerceos.mobile.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject

/** Every CommerceOS answer: {data, error}. */
@Serializable
data class Envelope<T>(val data: T? = null, val error: ErrorBody? = null)

@Serializable
data class ErrorBody(val code: String = "", val message: String = "")

/** GET /mobile/config: what the app needs before signing in. */
@Serializable
data class MobileConfig(
    val name: String = "",
    @SerialName("login_url") val loginUrl: String,
    @SerialName("min_app_version") val minAppVersion: String = "",
)

@Serializable
data class User(val id: String, val name: String = "", val email: String = "", val role: String = "")

@Serializable
data class Tenant(val id: String, val name: String = "")

/** POST /iam/devices/token: the device this phone now is, and a first access token. */
@Serializable
data class DeviceGrant(
    @SerialName("device_id") val deviceId: String,
    @SerialName("device_token") val deviceToken: String,
    @SerialName("access_token") val accessToken: String,
    @SerialName("access_expires_at") val accessExpiresAt: String = "",
    val user: User,
    val tenant: Tenant,
)

/** POST /iam/devices/session: a fresh access token for the device. */
@Serializable
data class AccessGrant(
    @SerialName("access_token") val accessToken: String,
    @SerialName("access_expires_at") val accessExpiresAt: String = "",
)

/** GET /dashboard/today: one count per work queue. */
@Serializable
data class TodayQueue(
    @SerialName("to_pick") val toPick: Long = 0,
    @SerialName("to_pack") val toPack: Long = 0,
    @SerialName("stock_issues") val stockIssues: Long = 0,
    @SerialName("unmatched_skus") val unmatchedSkus: Long = 0,
    @SerialName("expiring_batches") val expiringBatches: Long = 0,
    @SerialName("expired_batches") val expiredBatches: Long = 0,
    @SerialName("ship_today") val shipToday: Long = 0,
)

/** How many orders the regular and frozen tabs of a queue hold. */
@Serializable
data class QueueCounts(val regular: Long = 0, val frozen: Long = 0)

@Serializable
data class OrderQueue(val total: Long = 0, val counts: QueueCounts? = null, val entries: List<QueueEntry> = emptyList())

/** One order in the picking queue; [lock] says who works it now. */
@Serializable
data class QueueEntry(
    @SerialName("sales_order") val order: SalesOrder,
    val lock: QueueLock? = null,
    @SerialName("in_packing") val inPacking: Boolean = false,
)

@Serializable
data class QueueLock(val activity: String = "", @SerialName("user_id") val userId: String = "")

@Serializable
data class Address(
    @SerialName("first_name") val firstName: String = "",
    @SerialName("last_name") val lastName: String = "",
    val company: String = "",
    @SerialName("address_1") val address1: String = "",
    val postcode: String = "",
    val city: String = "",
    val country: String = "",
)

@Serializable
data class LocalDelivery(val date: String = "", @SerialName("slot_start") val slotStart: String = "", @SerialName("slot_end") val slotEnd: String = "")

/** The parts of a sales order the app shows. */
@Serializable
data class SalesOrder(
    val id: String,
    val number: String = "",
    @SerialName("external_order_id") val externalOrderId: String = "",
    val status: String = "",
    val billing: Address? = null,
    val shipping: Address? = null,
    @SerialName("ship_by_date") val shipByDate: String? = null,
    @SerialName("local_delivery") val localDelivery: LocalDelivery? = null,
    @SerialName("shipping_method_title") val shippingMethodTitle: String = "",
    @SerialName("customer_note") val customerNote: String = "",
    @SerialName("occurred_at") val occurredAt: String = "",
)

@Serializable
data class SalesOrderLine(
    val id: String,
    @SerialName("sku_id") val skuId: String? = null,
    @SerialName("free_line") val freeLine: Boolean = false,
    val name: String = "",
    @SerialName("sku_code") val skuCode: String = "",
    val barcode: String = "",
    val quantity: Long = 0,
    @SerialName("stock_status") val stockStatus: String = "",
    @SerialName("refunded_quantity") val refundedQuantity: Long = 0,
    /** The batches the line's stock was taken from (GET /sales-orders/{id} only). */
    val batches: List<LineBatch> = emptyList(),
)

/** How much of an order line was taken from one batch (lot). */
@Serializable
data class LineBatch(
    @SerialName("batch_id") val batchId: String = "",
    @SerialName("lot_number") val lotNumber: String = "",
    @SerialName("expiry_date") val expiryDate: String? = null,
    val quantity: Long = 0,
)

/** GET /sales-orders/{id}. */
@Serializable
data class SalesOrderDetail(
    @SerialName("sales_order") val order: SalesOrder,
    @SerialName("line_items") val lines: List<SalesOrderLine> = emptyList(),
)

/** A product as GET /pms/products lists it (the first SKU's price). */
@Serializable
data class ProductItem(
    val id: String,
    val name: String = "",
    val status: String = "",
    @SerialName("price_minor_units") val priceMinorUnits: Long? = null,
    @SerialName("sale_price_minor_units") val salePriceMinorUnits: Long? = null,
    @SerialName("currency_code") val currencyCode: String? = null,
)

/** GET /pms/products/{id}: the product and its variants, each with its SKUs, kept as the server sent them. */
@Serializable
data class ProductDetail(val product: ProductItem, val variants: List<JsonObject> = emptyList())

/** GET /pms/skus/barcode-lookup/{code}. */
@Serializable
data class ResolvedBarcode(val sku: JsonObject, @SerialName("product_name") val productName: String = "")

/** GET /pms/skus/{id}: enough to find the SKU's product. */
@Serializable
data class SkuSummary(val id: String, @SerialName("product_id") val productId: String)

/** A stock batch (lot), or the general un-lotted stock of a warehouse. */
@Serializable
data class Batch(
    val id: String = "",
    @SerialName("warehouse_id") val warehouseId: String = "",
    @SerialName("lot_number") val lotNumber: String = "",
    @SerialName("expiry_date") val expiryDate: String? = null,
    val quantity: Long = 0,
    @SerialName("is_general_ledger") val general: Boolean = false,
)

@Serializable
data class Warehouse(val id: String, val name: String = "", val active: Boolean = true)

/** POST /promotions answer: the warnings worth showing. */
@Serializable
data class CreatedPromotion(val warnings: List<String> = emptyList())

@Serializable
data class ExpiryWindow(
    @SerialName("window_days") val days: Int,
    @SerialName("open_count") val openCount: Int = 0,
    @SerialName("acknowledged_count") val acknowledgedCount: Int = 0,
)

@Serializable
data class ExpiringBatch(
    @SerialName("batch_id") val batchId: String,
    @SerialName("lot_number") val lotNumber: String = "",
    @SerialName("expiry_date") val expiryDate: String = "",
    @SerialName("days_left") val daysLeft: Int = 0,
    val quantity: Long = 0,
    @SerialName("warehouse_name") val warehouseName: String = "",
    @SerialName("sku_id") val skuId: String = "",
    @SerialName("sku_code") val skuCode: String = "",
    @SerialName("product_name") val productName: String = "",
    @SerialName("weight_pool") val weightPool: Boolean = false,
)

/** GET /inventory/batches/close-to-expiry: one window's batches and every window's counts. */
@Serializable
data class CloseToExpiry(
    val window: ExpiryWindow? = null,
    val windows: List<ExpiryWindow> = emptyList(),
    val items: List<ExpiringBatch> = emptyList(),
    val total: Int = 0,
)

@Serializable
data class Permissions(val permissions: List<String> = emptyList())

@Serializable
data class ModuleState(val id: String, val enabled: Boolean)

@Serializable
data class IncomingUpload(val data: IncomingDocument? = null, @SerialName("already_stored") val alreadyStored: Boolean = false)

@Serializable
data class IncomingDocument(val id: String)

/** The incoming document kinds: the app sends purchase_invoice; receipt may still be in an outbox from an older version. */
enum class IncomingKind(val wire: String) {
    PurchaseInvoice("purchase_invoice"),
    Receipt("receipt"),
    ;

    companion object {
        fun of(wire: String): IncomingKind = entries.firstOrNull { it.wire == wire } ?: PurchaseInvoice
    }
}

internal val json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
}
