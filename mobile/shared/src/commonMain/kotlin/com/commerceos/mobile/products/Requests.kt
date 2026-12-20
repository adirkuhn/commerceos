package com.commerceos.mobile.products

import com.commerceos.mobile.api.ApiRequest
import com.commerceos.mobile.api.Batch
import com.commerceos.mobile.api.segment
import com.commerceos.mobile.home.Abilities
import com.commerceos.mobile.time.endOfDay
import com.commerceos.mobile.time.startOfDay
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/**
 * Every field of PATCH /pms/skus/{id} (api/pms/openapi.yaml,
 * UpdateSKURequest). The PATCH replaces the whole SKU: a field left out is
 * cleared, so each one is sent back as the SKU has it.
 */
val SKU_UPDATE_FIELDS = listOf(
    "sku_code", "barcode", "price_minor_units", "sale_price_minor_units", "sale_end_date", "currency_code",
    "weight_grams", "length_mm", "width_mm", "height_mm", "is_virtual", "tracks_expiry",
    "case_of_sku_id", "units_per_case", "unit_type", "portioned_from_sku_id", "scale_code",
    "pricing_mode", "price_per_kilo_minor_units", "vat_code_id", "status",
)

/** Why a price can't be saved. */
enum class PriceProblem { Missing, SaleAbovePrice, SaleEndWithoutSale }

fun priceProblem(price: Long?, salePrice: Long?, saleEnd: String?): PriceProblem? = when {
    price == null || price < 0 -> PriceProblem.Missing
    salePrice != null && salePrice > price -> PriceProblem.SaleAbovePrice
    salePrice == null && saleEnd != null -> PriceProblem.SaleEndWithoutSale
    else -> null
}

/**
 * The SKU [sku] (as the server sent it) with a new price and sale: every
 * other field stays as it is. No sale clears the sale price and its end.
 */
fun priceChange(sku: JsonObject, price: Long, salePrice: Long?, saleEnd: String?): ApiRequest {
    val id = sku.getValue("id").jsonPrimitive.content
    val body = buildJsonObject {
        for (field in SKU_UPDATE_FIELDS) {
            val value: JsonElement? = sku[field]
            // The request's barcode is a string: a SKU without one sends none.
            if (value == null || (field == "barcode" && value is JsonNull)) continue
            put(field, value)
        }
        put("price_minor_units", price)
        put("sale_price_minor_units", salePrice?.let { JsonPrimitive(it) } ?: JsonNull)
        put("sale_end_date", saleEnd?.takeIf { salePrice != null }?.let { JsonPrimitive(it) } ?: JsonNull)
    }
    return ApiRequest("PATCH", "/pms/skus/${segment(id)}", body)
}

/** A change to a SKU's stock, booked in the stock ledger by the server. */
sealed interface StockAction {
    val warehouseId: String

    /** A count of a batch, or of the general stock when [batchId] is null: the server books the difference. */
    data class Recount(override val warehouseId: String, val batchId: String?, val counted: Long) : StockAction

    /** Goods received into an existing batch. */
    data class AddToBatch(override val warehouseId: String, val batchId: String, val quantity: Long) : StockAction

    /** Goods received as a new batch with its lot and expiry. */
    data class NewBatch(override val warehouseId: String, val lot: String, val expiry: String?, val quantity: Long) : StockAction

    /** Goods received into the general (un-lotted) stock: a receipt movement, as receive would make a new batch. */
    data class AddToGeneral(override val warehouseId: String, val quantity: Long) : StockAction

    /** Stock written off from a batch, or the general stock when [batchId] is null; [available] is what the row holds. */
    data class Remove(override val warehouseId: String, val batchId: String?, val quantity: Long, val reason: RemoveReason, val available: Long) : StockAction
}

/** Why stock is removed: the write-off's type (damaged or lost) and the reason it records. */
enum class RemoveReason(val type: String, val wire: String) {
    Damaged("damaged", "Damaged"),
    Expired("lost", "Expired"),
    Lost("lost", "Lost"),
}

/** What a stock row (the general stock of a warehouse, or a batch) can be changed by. */
enum class RowAction { Add, Remove, Recount }

/**
 * The actions a row offers the user's role: received goods go into a
 * batch through receive (open to every role) or into the general stock
 * through a receipt movement (its own rule); removing and recounting each
 * need their rule. An empty list: the row can't be changed.
 */
fun rowActions(row: Batch, abilities: Abilities): List<RowAction> = buildList {
    if (if (row.general) abilities.addGeneral else abilities.receive) add(RowAction.Add)
    if (abilities.remove) add(RowAction.Remove)
    if (abilities.recount) add(RowAction.Recount)
}

/** The change [action] with [quantity] makes to [row]: a removal is damaged unless [reason] says otherwise. */
fun stockActionFor(row: Batch, action: RowAction, quantity: Long, reason: RemoveReason?): StockAction {
    val batchId = row.id.takeIf { !row.general }
    return when (action) {
        RowAction.Add -> if (batchId == null) StockAction.AddToGeneral(row.warehouseId, quantity) else StockAction.AddToBatch(row.warehouseId, batchId, quantity)
        RowAction.Remove -> StockAction.Remove(row.warehouseId, batchId, quantity, reason ?: RemoveReason.Damaged, row.quantity)
        RowAction.Recount -> StockAction.Recount(row.warehouseId, batchId, quantity)
    }
}

/** What [row] holds once [action] with [quantity] is booked. */
fun quantityAfter(row: Batch, action: RowAction, quantity: Long): Long = when (action) {
    RowAction.Add -> row.quantity + quantity
    RowAction.Remove -> row.quantity - quantity
    RowAction.Recount -> quantity
}

/**
 * The request for a stock action: a recount (POST …/recount, batch_id
 * null for the general stock); a receipt into a batch or a new batch
 * (POST …/receive, which creates the batch and books its stock in one
 * go) or into the general stock (POST …/movements, type receipt); a
 * write-off (POST …/mark-damaged-lost).
 */
fun stockRequest(skuId: String, action: StockAction): ApiRequest {
    val sku = segment(skuId)
    return when (action) {
        is StockAction.Recount -> ApiRequest(
            "POST", "/inventory/skus/$sku/recount",
            buildJsonObject {
                put("warehouse_id", action.warehouseId)
                put("batch_id", action.batchId?.let { JsonPrimitive(it) } ?: JsonNull)
                put("counted_quantity", action.counted)
            },
        )
        is StockAction.AddToBatch -> ApiRequest(
            "POST", "/inventory/skus/$sku/receive",
            buildJsonObject {
                put("warehouse_id", action.warehouseId)
                put("quantity", action.quantity)
                put("batch_id", action.batchId)
            },
        )
        is StockAction.NewBatch -> ApiRequest(
            "POST", "/inventory/skus/$sku/receive",
            buildJsonObject {
                put("warehouse_id", action.warehouseId)
                put("quantity", action.quantity)
                put("lot_number", action.lot.trim())
                put("expiry_date", action.expiry?.let { JsonPrimitive(it) } ?: JsonNull)
            },
        )
        is StockAction.AddToGeneral -> ApiRequest(
            "POST", "/inventory/skus/$sku/movements",
            buildJsonObject {
                put("warehouse_id", action.warehouseId)
                put("batch_id", JsonNull)
                put("type", "receipt")
                put("quantity_delta", action.quantity)
            },
        )
        is StockAction.Remove -> ApiRequest(
            "POST", "/inventory/skus/$sku/mark-damaged-lost",
            buildJsonObject {
                put("warehouse_id", action.warehouseId)
                put("batch_id", action.batchId?.let { JsonPrimitive(it) } ?: JsonNull)
                put("quantity", action.quantity)
                put("type", action.reason.type)
                put("reason", action.reason.wire)
            },
        )
    }
}

/** Why a stock action can't be saved. */
enum class StockProblem { NoWarehouse, Quantity, Expiry, TooMany }

fun stockProblem(action: StockAction, validDate: (String) -> Boolean): StockProblem? = when {
    action.warehouseId.isBlank() -> StockProblem.NoWarehouse
    action is StockAction.Recount && action.counted < 0 -> StockProblem.Quantity
    action is StockAction.AddToBatch && action.quantity < 1 -> StockProblem.Quantity
    action is StockAction.NewBatch && action.quantity < 1 -> StockProblem.Quantity
    action is StockAction.AddToGeneral && action.quantity < 1 -> StockProblem.Quantity
    action is StockAction.Remove && action.quantity < 1 -> StockProblem.Quantity
    action is StockAction.Remove && action.quantity > action.available -> StockProblem.TooMany
    action is StockAction.NewBatch && action.expiry != null && !validDate(action.expiry) -> StockProblem.Expiry
    else -> null
}

/** A SKU's stock: the general (un-lotted) stock per warehouse, the batches still good, and the total. */
data class StockView(val general: List<Batch>, val batches: List<Batch>, val total: Long)

/**
 * The stock as the phone shows it: batches whose expiry date has passed
 * are left out (the server already leaves them out with hide_expired;
 * this keeps to it whatever the server's day), soonest expiry first.
 * The total is what is shown.
 */
fun stockViewOf(rows: List<Batch>, today: String): StockView {
    val general = rows.filter { it.general }
    val batches = rows.filter { !it.general && (it.expiryDate == null || it.expiryDate >= today) }
        .sortedWith(compareBy<Batch> { it.expiryDate == null }.thenBy { it.expiryDate }.thenBy { it.lotNumber })
    return StockView(general, batches, (general + batches).sumOf { it.quantity })
}

/** The promotion types the API knows (api/promotions/openapi.yaml, PromotionType). */
enum class DiscountType(val wire: String) { Percentage("percentage"), FixedAmount("fixed_amount"), FixedPrice("fixed_price") }

/**
 * A promotion for one SKU. [value] is basis points for a percentage
 * (1000 = 10 %), else minor units: the amount off, or the price itself.
 */
data class PromotionForm(
    val name: String,
    val type: DiscountType,
    val value: Long,
    val startsOn: String,
    val endsOn: String?,
    val active: Boolean,
)

enum class PromotionProblem { Name, Value, Dates }

fun promotionProblem(form: PromotionForm, validDate: (String) -> Boolean): PromotionProblem? = when {
    form.name.isBlank() -> PromotionProblem.Name
    form.value <= 0 || (form.type == DiscountType.Percentage && form.value > 10_000) -> PromotionProblem.Value
    !validDate(form.startsOn) -> PromotionProblem.Dates
    form.endsOn != null && (!validDate(form.endsOn) || form.endsOn < form.startsOn) -> PromotionProblem.Dates
    else -> null
}

/**
 * POST /promotions for one SKU: one line with the promotion's own type.
 * It starts at the start of its first day and ends at the end of its last,
 * in this phone's time zone ([offsetOf] gives the offset on a day).
 */
fun promotionRequest(skuId: String, form: PromotionForm, offsetOf: (String) -> Int): ApiRequest = ApiRequest(
    "POST", "/promotions",
    buildJsonObject {
        put("name", form.name.trim())
        put("type", form.type.wire)
        put("starts_at", startOfDay(form.startsOn, offsetOf(form.startsOn)))
        put("ends_at", form.endsOn?.let { JsonPrimitive(endOfDay(it, offsetOf(it))) } ?: JsonNull)
        put("status", if (form.active) "active" else "draft")
        put(
            "lines",
            buildJsonArray {
                add(
                    buildJsonObject {
                        put("sku_id", skuId)
                        put("discount_type", form.type.wire)
                        put("discount_value", form.value)
                    },
                )
            },
        )
    },
)

/**
 * An amount typed in: "4,99", "4.99", "1.234,50", "€ 12" → minor units
 * (2 decimals). The last . or , followed by 1 or 2 digits is the decimal
 * mark; null for anything else.
 */
fun parseMoney(text: String): Long? {
    val clean = text.trim().removePrefix("€").trim().replace(" ", "")
    if (clean.isEmpty() || !Regex("""\d[\d.,]*""").matches(clean)) return null
    val mark = clean.indexOfLast { it == '.' || it == ',' }
    val decimals = if (mark >= 0) clean.substring(mark + 1) else ""
    val (whole, fraction) = if (mark >= 0 && decimals.length in 1..2) {
        clean.substring(0, mark) to decimals.padEnd(2, '0')
    } else {
        clean to "00"
    }
    val digits = whole.filter { it.isDigit() }
    if (digits.isEmpty() || digits.length > 12) return null
    return digits.toLong() * 100 + fraction.toLong()
}

/** A percentage typed in, "12,5" → 1250 basis points; null for anything else. */
fun parsePercent(text: String): Long? {
    val clean = text.trim().removeSuffix("%").trim().replace(',', '.')
    if (!Regex("""\d{1,3}(\.\d{1,2})?""").matches(clean)) return null
    val (whole, fraction) = clean.split('.').let { it[0] to it.getOrElse(1) { "" }.padEnd(2, '0') }
    return whole.toLong() * 100 + fraction.toLong()
}

/** A whole count typed in; null for anything else. */
fun parseCount(text: String): Long? = text.trim().takeIf { Regex("""\d{1,9}""").matches(it) }?.toLong()

/**
 * The codes to look a scan up by, in order: what was read, then the same
 * product's other spelling — a UPC-A read as EAN-13 with a leading 0 (iOS
 * reads them so), or the other way round.
 */
fun scanCandidates(code: String): List<String> {
    val c = code.trim()
    return when {
        c.length == 13 && c.startsWith('0') && c.all { it.isDigit() } -> listOf(c, c.drop(1))
        c.length == 12 && c.all { it.isDigit() } -> listOf(c, "0$c")
        else -> listOf(c)
    }.filter { it.isNotEmpty() }
}
