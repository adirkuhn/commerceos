package com.commerceos.mobile.products

import com.commerceos.mobile.FakeServer
import com.commerceos.mobile.FakeSession
import com.commerceos.mobile.json
import com.commerceos.mobile.text
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ProductsModelTest {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @AfterTest
    fun stop() = scope.cancel()

    private val product = """{"data":{"product":{"id":"p1","name":"Apples"},"variants":[
        {"id":"v1","name":"Small","skus":[{"id":"s1","sku_code":"APL-S","price_minor_units":299,"currency_code":"EUR","status":"active","vat_code_id":"vat-1"}]},
        {"id":"v2","name":"Large","skus":[{"id":"s2","sku_code":"APL-L","price_minor_units":499,"currency_code":"EUR","status":"active"}]}]}}"""

    private val server = FakeServer { request ->
        val path = request.url.encodedPath
        when {
            path == "/api/v1/pms/skus/barcode-lookup/0012345678905" -> json("""{"error":{"code":"SKU_NOT_FOUND","message":"no"}}""", HttpStatusCode.NotFound)
            path == "/api/v1/pms/skus/barcode-lookup/012345678905" -> json("""{"data":{"sku":{"id":"s2","sku_code":"APL-L"},"product_name":"Apples"}}""")
            path.startsWith("/api/v1/pms/skus/barcode-lookup/") -> json("""{"error":{"code":"SKU_NOT_FOUND","message":"no"}}""", HttpStatusCode.NotFound)
            path == "/api/v1/pms/skus/s2" && request.method == HttpMethod.Get -> json("""{"data":{"id":"s2","product_id":"p1"}}""")
            path == "/api/v1/pms/skus/s2" && request.method == HttpMethod.Patch -> json("""{"data":{"id":"s2"}}""")
            path == "/api/v1/pms/products/p1" -> json(product)
            path == "/api/v1/pms/products" -> json("""{"data":[{"id":"p1","name":"Apples"}],"total":1}""")
            path == "/api/v1/inventory/warehouses" -> json("""{"data":[{"id":"wh-1","name":"Shop","active":true}]}""")
            path.endsWith("/batches") -> json("""{"data":[{"id":"","warehouse_id":"wh-1","quantity":3,"is_general_ledger":true}]}""")
            path == "/api/v1/inventory/skus/s2/recount" ->
                json("""{"data":null,"error":{"code":"RECOUNT_INVALID","message":"Counted quantity is not valid"}}""", HttpStatusCode.UnprocessableEntity)
            else -> json("""{"error":{"code":"NOT_FOUND","message":"Not found"}}""", HttpStatusCode.NotFound)
        }
    }

    @Test
    fun aScannedUpcOpensItsProductOnThatSku() = runTest {
        val model = ProductsModel(FakeSession(server), scope)

        model.scanned("0012345678905")
        val detail = withTimeout(5_000) { model.detail.first { it != null && !it.loading && it.stock != null } }!!

        assertEquals("s2", detail.selected)
        assertEquals("Apples", detail.name)
        assertEquals(listOf("Small · APL-S", "Large · APL-L"), detail.options.map { it.label })
        assertEquals(3, detail.stock?.total)
        assertTrue(server.requests.none { it.url.encodedPath.contains("evil") })
    }

    @Test
    fun anUnknownCodeSaysSo() = runTest {
        val model = ProductsModel(FakeSession(server), scope)
        model.scanned("4000000000000")
        val state = withTimeout(5_000) { model.state.first { it.notFound != null } }
        assertEquals("4000000000000", state.notFound)
        assertNull(model.detail.value)
    }

    @Test
    fun aNewPriceIsAFullReplaceOfTheSelectedSku() = runTest {
        val model = ProductsModel(FakeSession(server), scope)
        model.open("p1", "s2")
        withTimeout(5_000) { model.detail.first { it != null && !it.loading } }

        assertNull(model.changePrice(549, null, null))

        val patch = server.requests.last { it.method == HttpMethod.Patch }
        val body = Json.parseToJsonElement(patch.text()).jsonObject
        assertEquals("549", body["price_minor_units"]!!.jsonPrimitive.content)
        assertEquals("APL-L", body["sku_code"]!!.jsonPrimitive.content)
        assertEquals("active", body["status"]!!.jsonPrimitive.content)
    }

    @Test
    fun aRefusedStockChangeGivesTheServersText() = runTest {
        val model = ProductsModel(FakeSession(server), scope)
        model.open("p1", "s2")
        withTimeout(5_000) { model.detail.first { it != null && !it.loading } }

        assertEquals("Counted quantity is not valid", model.changeStock(StockAction.Recount("wh-1", null, 2)))
    }
}
