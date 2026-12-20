package com.commerceos.mobile.products

import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.ProductItem
import com.commerceos.mobile.api.Warehouse
import com.commerceos.mobile.api.json
import com.commerceos.mobile.app.Session
import com.commerceos.mobile.app.errorText
import com.commerceos.mobile.time.isDate
import com.commerceos.mobile.time.offsetOn
import com.commerceos.mobile.time.today
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive

/** The fields of a SKU the phone shows. */
@Serializable
data class SkuFields(
    val id: String,
    @SerialName("sku_code") val skuCode: String = "",
    val barcode: String? = null,
    @SerialName("price_minor_units") val price: Long = 0,
    @SerialName("sale_price_minor_units") val salePrice: Long? = null,
    @SerialName("sale_end_date") val saleEnd: String? = null,
    @SerialName("currency_code") val currency: String = "EUR",
    @SerialName("unit_type") val unitType: String = "unit",
)

/** One SKU of the product to pick from; [raw] is the SKU as the server sent it, for the full-replace PATCH. */
data class SkuOption(val label: String, val fields: SkuFields, val raw: JsonObject)

/** The SKUs of a product detail, labelled by their variant when there is more than one. */
fun skuOptionsOf(variants: List<JsonObject>): List<SkuOption> {
    val all = variants.flatMap { variant ->
        val name = variant["name"]?.jsonPrimitive?.content.orEmpty()
        (variant["skus"] as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }.map { name to it }
    }
    return all.map { (variant, raw) ->
        val fields = json.decodeFromJsonElement(SkuFields.serializer(), raw)
        val label = listOf(variant.takeIf { all.size > 1 }, fields.skuCode).filter { !it.isNullOrBlank() }.joinToString(" · ")
        SkuOption(label, fields, raw)
    }
}

data class ProductsState(
    val search: String = "",
    val results: List<ProductItem> = emptyList(),
    val loading: Boolean = false,
    val error: String? = null,
    /** A scanned code that matched no SKU. */
    val notFound: String? = null,
    val looking: Boolean = false,
)

data class ProductDetailState(
    val productId: String,
    val name: String = "",
    val options: List<SkuOption> = emptyList(),
    val selected: String? = null,
    val stock: StockView? = null,
    val warehouses: List<Warehouse> = emptyList(),
    val loading: Boolean = true,
    val error: String? = null,
) {
    val sku: SkuOption? get() = options.firstOrNull { it.fields.id == selected }
}

/** The Products tab: search, scan, one product's price and stock, and changing them. */
class ProductsModel(private val session: Session, private val scope: CoroutineScope) {
    private val _state = MutableStateFlow(ProductsState())
    val state: StateFlow<ProductsState> = _state.asStateFlow()

    private val _detail = MutableStateFlow<ProductDetailState?>(null)
    val detail: StateFlow<ProductDetailState?> = _detail.asStateFlow()

    private var searching: Job? = null
    private var loaded = false

    /** Lists the first products the first time the tab is shown. */
    fun ensureLoaded() {
        if (!loaded) refresh()
    }

    /** A search typed in: asked once typing pauses; empty lists the first products. */
    fun setSearch(text: String) {
        _state.update { it.copy(search = text, notFound = null) }
        search(text, pause = SEARCH_PAUSE_MS)
    }

    fun refresh() = search(_state.value.search, pause = 0)

    private fun search(text: String, pause: Long) {
        searching?.cancel()
        _state.update { it.copy(loading = true, error = null) }
        loaded = true
        searching = scope.launch {
            if (pause > 0) delay(pause)
            try {
                val found = session.call { it.products(text.trim(), page = 1, perPage = PAGE_SIZE) }
                _state.update { it.copy(results = found, loading = false) }
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                _state.update { it.copy(loading = false, error = errorText(e)) }
            }
        }
    }

    /** A code read by the camera: looked up as a barcode, then its product opened. */
    fun scanned(code: String) {
        _state.update { it.copy(looking = true, notFound = null, error = null) }
        scope.launch {
            try {
                val sku = lookup(code)
                if (sku == null) {
                    _state.update { it.copy(looking = false, notFound = code.trim()) }
                    return@launch
                }
                val skuId = sku.getValue("id").jsonPrimitive.content
                val productId = session.call { it.skuSummary(skuId) }.productId
                _state.update { it.copy(looking = false) }
                open(productId, skuId)
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                _state.update { it.copy(looking = false, error = errorText(e)) }
            }
        }
    }

    private suspend fun lookup(code: String): JsonObject? {
        for (candidate in scanCandidates(code)) {
            try {
                return session.call { it.lookupBarcode(candidate) }.sku
            } catch (e: ApiException) {
                if (e.status != 404) throw e
            }
        }
        return null
    }

    fun open(productId: String, skuId: String? = null) {
        _detail.value = ProductDetailState(productId, selected = skuId)
        scope.launch { load(productId, skuId) }
    }

    fun close() {
        _detail.value = null
    }

    /** Forgets the shop's products (signing out). */
    fun reset() {
        searching?.cancel()
        loaded = false
        _state.value = ProductsState()
        _detail.value = null
    }

    fun select(skuId: String) {
        val d = _detail.value ?: return
        _detail.value = d.copy(selected = skuId, stock = null)
        scope.launch { loadStock(d.productId, skuId) }
    }

    /** Loads the product again, after a change. */
    fun reload() {
        val d = _detail.value ?: return
        scope.launch { load(d.productId, d.selected) }
    }

    private suspend fun load(productId: String, skuId: String?) {
        try {
            val (product, warehouses) = coroutineScope {
                val product = async { session.call { it.product(productId) } }
                val warehouses = async { runCatching { session.call { it.warehouses() } }.getOrDefault(emptyList()) }
                product.await() to warehouses.await()
            }
            val options = skuOptionsOf(product.variants)
            val selected = skuId?.takeIf { id -> options.any { it.fields.id == id } } ?: options.firstOrNull()?.fields?.id
            _detail.update {
                if (it?.productId != productId) it else it.copy(
                    name = product.product.name, options = options, selected = selected,
                    warehouses = warehouses.filter { w -> w.active }, loading = false, error = null,
                )
            }
            if (selected != null) loadStock(productId, selected)
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            _detail.update { if (it?.productId != productId) it else it.copy(loading = false, error = errorText(e)) }
        }
    }

    private suspend fun loadStock(productId: String, skuId: String) {
        try {
            val rows = session.call { it.batches(skuId) }
            _detail.update { if (it?.productId != productId || it.selected != skuId) it else it.copy(stock = stockViewOf(rows, today())) }
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            // Stock the role may not read stays out; the price still shows.
            _detail.update { if (it?.productId != productId) it else it.copy(stock = null) }
        }
    }

    /** Saves a new price; null when saved, else the error to show ("" when the server could not be reached). */
    suspend fun changePrice(price: Long, salePrice: Long?, saleEnd: String?): String? {
        val sku = _detail.value?.sku ?: return ""
        return write { it.send(priceChange(sku.raw, price, salePrice, saleEnd)) }
    }

    suspend fun changeStock(action: StockAction): String? {
        val sku = _detail.value?.sku ?: return ""
        return write { it.send(stockRequest(sku.fields.id, action)) }
    }

    /** Creates a promotion for the selected SKU; the server's warnings come back in [onWarnings]. */
    suspend fun createPromotion(form: PromotionForm, onWarnings: (List<String>) -> Unit = {}): String? {
        val sku = _detail.value?.sku ?: return ""
        return write {
            val body = it.send(promotionRequest(sku.fields.id, form, ::offsetOn))
            runCatching { json.decodeFromString(PromotionAnswer.serializer(), body).data?.warnings }.getOrNull()
                ?.takeIf { w -> w.isNotEmpty() }?.let(onWarnings)
        }
    }

    private suspend fun write(block: suspend (com.commerceos.mobile.api.CommerceApi) -> Unit): String? = try {
        session.call { block(it) }
        reload()
        null
    } catch (e: Exception) {
        if (e is CancellationException) throw e
        errorText(e)
    }

    @Serializable
    private data class PromotionAnswer(val data: com.commerceos.mobile.api.CreatedPromotion? = null)

    companion object {
        const val PAGE_SIZE = 40
        private const val SEARCH_PAUSE_MS = 350L

        /** Whether a text is a real date, for the forms. */
        fun validDate(text: String) = isDate(text)
    }
}
