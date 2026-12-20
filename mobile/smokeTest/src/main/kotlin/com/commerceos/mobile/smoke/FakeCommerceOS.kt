package com.commerceos.mobile.smoke

import android.util.Base64
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.RecordedRequest
import java.util.concurrent.CopyOnWriteArrayList

/**
 * A CommerceOS server with made-up data, enough for the app to connect,
 * sign in and fill every tab: GET /mobile/config, the device login, the
 * home figures, an order whose lines took stock from batches, a product
 * search, a product with its stock rows, and the close-to-expiry list.
 */
class FakeCommerceOS(private val base: () -> String) : Dispatcher() {
    /** The paths asked for, in order. */
    val requests = CopyOnWriteArrayList<String>()

    override fun dispatch(request: RecordedRequest): MockResponse {
        val path = request.path.orEmpty()
        requests += path
        val route = path.substringBefore('?')
        val data = when (route) {
            "/api/v1/mobile/config" -> """{"name":"$SHOP","login_url":"${base()}/login","min_app_version":""}"""
            "/api/v1/iam/devices/token" ->
                """{"device_id":"device-1","device_token":"device-token","access_token":"$ACCESS_TOKEN",""" +
                    """"user":{"id":"user-1","name":"$USER","role":"owner"},"tenant":{"id":"tenant-1","name":"$SHOP"}}"""
            "/api/v1/iam/devices/session" -> """{"access_token":"$ACCESS_TOKEN"}"""
            "/api/v1/dashboard/today" -> """{"to_pick":4,"to_pack":7,"ship_today":3,"stock_issues":1,"expiring_batches":1}"""
            "/api/v1/packing-queue" -> """{"total":7,"counts":{"regular":5,"frozen":2}}"""
            "/api/v1/settings/modules" -> """[{"id":"financial","enabled":true}]"""
            "/api/v1/iam/me/permissions" -> """{"permissions":[]}"""
            "/api/v1/picking-queue" ->
                """{"total":1,"counts":{"regular":1,"frozen":0},"entries":[{"sales_order":{"id":"order-1","number":"$ORDER",""" +
                    """"billing":{"first_name":"Ann","last_name":"Example"},"ship_by_date":"2026-12-22"},"lock":null,"in_packing":false}]}"""
            "/api/v1/sales-orders/order-1" ->
                """{"sales_order":{"id":"order-1","number":"$ORDER","billing":{"first_name":"Ann","last_name":"Example"},"ship_by_date":"2026-12-22",""" +
                    """"shipping_method_title":"Own delivery","customer_note":"Please leave at the back door."},"line_items":[""" +
                    """{"id":"line-1","sku_id":"sku-1","name":"$PRODUCT","sku_code":"$SKU","quantity":3,"stock_status":"decremented","batches":[""" +
                    """{"batch_id":"batch-1","lot_number":"L-1","expiry_date":"2027-01-05","quantity":2},""" +
                    """{"batch_id":"batch-3","lot_number":"L-3","expiry_date":"2027-02-14","quantity":1}]},""" +
                    """{"id":"line-2","sku_id":"sku-3","name":"Whole milk 1 L","sku_code":"MLK-1","quantity":2,"stock_status":"decremented","batches":[""" +
                    """{"batch_id":"batch-4","lot_number":"M-88","expiry_date":"2026-12-29","quantity":2}]},""" +
                    """{"id":"line-3","sku_id":"sku-4","name":"Sourdough bread","sku_code":"BRD-2","quantity":1,"stock_status":"pending","batches":[]}]}"""
            // Any search answers with names a fuzzy search for "gr app" finds.
            "/api/v1/pms/products" ->
                """[{"id":"product-1","name":"$PRODUCT","price_minor_units":499,"sale_price_minor_units":399,"currency_code":"EUR"},""" +
                    """{"id":"product-2","name":"Granny Smith apples","price_minor_units":549,"currency_code":"EUR"},""" +
                    """{"id":"product-3","name":"Grape and apple juice","price_minor_units":299,"currency_code":"EUR"}]"""
            "/api/v1/pms/products/product-1" ->
                """{"product":{"id":"product-1","name":"$PRODUCT"},"variants":[{"id":"variant-1","name":"","skus":[""" +
                    """{"id":"sku-1","sku_code":"$SKU","barcode":"8712345678906","price_minor_units":499,"sale_price_minor_units":399,""" +
                    """"sale_end_date":"2026-12-31","currency_code":"EUR","status":"active","unit_type":"unit"}]}]}"""
            "/api/v1/inventory/warehouses" -> """[{"id":"warehouse-1","name":"Shop","active":true}]"""
            "/api/v1/inventory/skus/sku-1/batches" ->
                """[{"id":"","warehouse_id":"warehouse-1","lot_number":"","quantity":5,"is_general_ledger":true},""" +
                    """{"id":"batch-1","warehouse_id":"warehouse-1","lot_number":"L-1","expiry_date":"2027-01-05","quantity":12,"is_general_ledger":false},""" +
                    """{"id":"batch-3","warehouse_id":"warehouse-1","lot_number":"L-3","expiry_date":"2027-02-14","quantity":3,"is_general_ledger":false}]"""
            // Received goods into a batch: the app only needs a 2xx.
            "/api/v1/inventory/skus/sku-1/receive" -> """{"movement":{"id":"movement-1"}}"""
            "/api/v1/inventory/batches/close-to-expiry" ->
                """{"today":"2026-12-20","window":{"window_days":30,"open_count":1},"windows":[{"window_days":30,"open_count":1},{"window_days":7,"open_count":0}],""" +
                    """"items":[{"batch_id":"batch-2","lot_number":"L-2","expiry_date":"2027-01-05","days_left":16,"quantity":4,""" +
                    """"warehouse_name":"Shop","sku_id":"sku-2","sku_code":"BAN-1","product_name":"$EXPIRING"}],"page":1,"per_page":100,"total":1}"""
            // The browser login page: the test hands the code back itself.
            "/login" -> return MockResponse().setHeader("Content-Type", "text/html").setBody("<html><body><h1>Sign in</h1></body></html>")
            else -> return MockResponse().setResponseCode(404).setHeader("Content-Type", "application/json")
                .setBody("""{"error":{"code":"NOT_FOUND","message":"Not found"}}""")
        }
        return MockResponse().setHeader("Content-Type", "application/json").setBody("""{"data":$data}""")
    }

    companion object {
        const val SHOP = "Smoke Test Shop"
        const val USER = "Smoke Tester"
        const val ORDER = "1042"
        const val PRODUCT = "Green apples"
        const val SKU = "APL-1"
        const val EXPIRING = "Bananas"

        /** A token shaped like the server's: the app only reads its role claim. */
        val ACCESS_TOKEN = listOf("""{"alg":"none"}""", """{"role":"owner"}""", "signature")
            .joinToString(".") { Base64.encodeToString(it.toByteArray(), Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING) }
    }
}
