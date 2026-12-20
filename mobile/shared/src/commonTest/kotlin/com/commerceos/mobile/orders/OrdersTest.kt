package com.commerceos.mobile.orders

import com.commerceos.mobile.FakeServer
import com.commerceos.mobile.FakeSession
import com.commerceos.mobile.eventually
import com.commerceos.mobile.api.Address
import com.commerceos.mobile.api.LineBatch
import com.commerceos.mobile.api.LocalDelivery
import com.commerceos.mobile.api.SalesOrder
import com.commerceos.mobile.api.SalesOrderDetail
import com.commerceos.mobile.api.SalesOrderLine
import com.commerceos.mobile.json
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class OrdersTest {
    @Test
    fun theQueueQueryAsksForTheViewThePageAndTheSearch() {
        assertEquals("/picking-queue?page=1&per_page=50", QueueQuery().path())
        assertEquals("/picking-queue?page=2&per_page=50&view=frozen", QueueQuery(QueueView.Frozen, page = 2).path())
        assertEquals("/picking-queue?page=1&per_page=50&view=regular&q=Jos%C3%A9%20%26%201042", QueueQuery(QueueView.Regular, search = "  José & 1042 ").path())
        assertEquals("/picking-queue?page=1&per_page=50", QueueQuery(search = "   ").path(), "a blank search searches nothing")
        assertEquals(QueueQuery.MAX_SEARCH, QueueQuery(search = "x".repeat(150)).path().substringAfter("q=").length)
    }

    @Test
    fun theOrderDetailListsWhatToPick() {
        val detail = SalesOrderDetail(
            SalesOrder(
                id = "o1", number = "", externalOrderId = "WC-77",
                billing = Address(firstName = "", lastName = ""), shipping = Address(firstName = "Ann", lastName = "Smith"),
                shipByDate = "2026-12-22", localDelivery = LocalDelivery("2026-12-23", "09:00", "12:00"),
                shippingMethodTitle = "Own delivery", customerNote = "  Ring twice ",
            ),
            listOf(
                SalesOrderLine("l1", skuId = "s1", name = "Apples", skuCode = "APL-1", quantity = 3, stockStatus = "decremented"),
                SalesOrderLine("l2", skuId = "s2", name = "Pears", skuCode = "PER-1", quantity = 2, stockStatus = "pending", refundedQuantity = 1),
                SalesOrderLine("l3", freeLine = true, name = "Gift wrap", quantity = 1),
                SalesOrderLine("l4", skuId = "s3", name = "Plums", quantity = 1, refundedQuantity = 1),
                SalesOrderLine("l5", skuId = null, name = "Unknown thing", skuCode = "ZZ", quantity = 1),
            ),
        )

        val view = orderViewOf(detail)

        assertEquals("WC-77", view.number, "no own number: the channel's")
        assertEquals("Ann Smith", view.customer, "no billing name: the shipping name")
        assertEquals("2026-12-22", view.shipBy)
        assertEquals("2026-12-23", view.deliveryDay)
        assertEquals("09:00–12:00", view.deliverySlot)
        assertEquals("Ring twice", view.note)
        assertEquals(
            listOf(
                LineView("APL-1", "Apples", 3, stockPending = false, linked = true),
                LineView("PER-1", "Pears", 1, stockPending = true, linked = true),
                LineView("ZZ", "Unknown thing", 1, stockPending = false, linked = false),
            ),
            view.lines,
            "free lines and refunded quantities are not picked",
        )
    }

    @Test
    fun eachLineShowsTheBatchesItsStockWasTakenFrom() {
        val split = listOf(LineBatch("b1", "L-1", "2027-01-05", 2), LineBatch("b2", "L-2", null, 1))
        val detail = SalesOrderDetail(
            SalesOrder("o1", number = "1042"),
            listOf(
                SalesOrderLine("l1", skuId = "s1", name = "Apples", skuCode = "APL-1", quantity = 3, stockStatus = "decremented", batches = split),
                SalesOrderLine("l2", skuId = "s2", name = "Pears", skuCode = "PER-1", quantity = 1, stockStatus = "pending"),
            ),
        )

        val lines = orderViewOf(detail).lines

        assertEquals(split, lines[0].batches, "a split line lists each batch with its quantity")
        assertEquals(emptyList(), lines[1].batches, "nothing taken yet: no batch")
    }

    @Test
    fun theOrderAnswerCarriesTheLinesBatches() {
        val detail = com.commerceos.mobile.api.json.decodeFromString(
            SalesOrderDetail.serializer(),
            """{"sales_order":{"id":"o1"},"line_items":[{"id":"l1","quantity":3,"batches":[""" +
                """{"batch_id":"b1","lot_number":"L-1","expiry_date":"2027-01-05","quantity":2},""" +
                """{"batch_id":"b2","lot_number":"L-2","expiry_date":null,"quantity":1}]},{"id":"l2","quantity":1}]}""",
        )
        assertEquals(listOf(LineBatch("b1", "L-1", "2027-01-05", 2), LineBatch("b2", "L-2", null, 1)), detail.lines[0].batches)
        assertEquals(emptyList(), detail.lines[1].batches, "an older server sends none")
    }

    @Test
    fun aCustomerIsTheBillingNameFirstThenACompany() {
        assertEquals("Bo Li", customerName(SalesOrder("o", billing = Address(firstName = "Bo", lastName = "Li"), shipping = Address(firstName = "X"))))
        assertEquals("Acme", customerName(SalesOrder("o", billing = Address(company = "Acme"))))
        assertEquals("", customerName(SalesOrder("o")))
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @AfterTest
    fun stop() = scope.cancel()

    @Test
    fun theTabAsksTheServerForEachViewAndSearch() = runTest {
        val server = FakeServer { request ->
            when (request.url.encodedPath) {
                "/api/v1/picking-queue" -> json(
                    """{"data":{"total":1,"counts":{"regular":4,"frozen":2},"entries":[{"sales_order":{"id":"o1","number":"1042"},"lock":null,"in_packing":false}]}}""",
                )
                "/api/v1/sales-orders/o1" -> json("""{"data":{"sales_order":{"id":"o1","number":"1042"},"line_items":[]}}""")
                else -> json("""{"error":{"code":"NOT_FOUND","message":"Not found"}}""", HttpStatusCode.NotFound)
            }
        }
        val model = OrdersModel(FakeSession(server), scope)

        model.setView(QueueView.Frozen)
        val loaded = eventually { model.state.first { !it.loading && it.entries.isNotEmpty() } }
        assertEquals(2, loaded.counts?.frozen)
        assertEquals("view=frozen", server.requests.last().url.encodedQuery.split('&').first { it.startsWith("view") })

        model.setSearch("1042")
        eventually { model.state.first { !it.loading && server.requests.last().url.parameters["q"] == "1042" } }
        assertEquals("frozen", server.requests.last().url.parameters["view"], "the search keeps the view")

        model.open("o1")
        val detail = eventually { model.detail.first { it?.loading == false } }
        assertEquals("1042", detail?.order?.number)
        model.close()
        assertNull(model.detail.value)
    }

    @Test
    fun aRefusalShowsTheServersOwnText() = runTest {
        val server = FakeServer { json("""{"error":{"code":"FORBIDDEN","message":"Your role may not see this"}}""", HttpStatusCode.Forbidden) }
        val model = OrdersModel(FakeSession(server), scope)
        model.refresh()
        val failed = eventually { model.state.first { it.error != null } }
        assertEquals("Your role may not see this", failed.error)
    }
}
