package com.commerceos.mobile.products

import com.commerceos.mobile.api.Batch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class RequestsTest {
    /** A SKU as GET /pms/products/{id} sends it, with every field set and some read-only ones. */
    private val sku = Json.parseToJsonElement(
        """{"id":"sku-1","tenant_id":"t1","variant_id":"v1","sku_code":"APL-1","barcode":"8712345678906",
        "price_minor_units":499,"sale_price_minor_units":399,"sale_end_date":"2026-12-31","currency_code":"EUR",
        "weight_grams":250,"length_mm":10,"width_mm":20,"height_mm":30,"is_virtual":false,"tracks_expiry":true,
        "case_of_sku_id":null,"units_per_case":null,"unit_type":"unit","portioned_from_sku_id":null,"scale_code":"12345",
        "pricing_mode":"fixed","price_per_kilo_minor_units":null,"vat_code_id":"vat-low","status":"active",
        "cost_price_minor_units":200,"created_at":"2026-01-01T00:00:00Z"}""",
    ).jsonObject

    @Test
    fun aNewPriceSendsEveryOtherFieldAsItIs() {
        val request = priceChange(sku, price = 549, salePrice = 449, saleEnd = "2027-01-15")
        val body = request.body!!

        assertEquals("PATCH", request.method)
        assertEquals("/pms/skus/sku-1", request.path)
        assertEquals(SKU_UPDATE_FIELDS.toSet(), body.keys, "every field of the full replace, and only those")
        for (field in SKU_UPDATE_FIELDS - setOf("price_minor_units", "sale_price_minor_units", "sale_end_date")) {
            assertEquals(sku[field], body[field], field)
        }
        assertEquals("549", body["price_minor_units"]!!.jsonPrimitive.content)
        assertEquals("449", body["sale_price_minor_units"]!!.jsonPrimitive.content)
        assertEquals("2027-01-15", body["sale_end_date"]!!.jsonPrimitive.content)
    }

    @Test
    fun noSaleClearsTheSalePriceAndItsEnd() {
        val body = priceChange(sku, price = 499, salePrice = null, saleEnd = "2027-01-15").body!!
        assertEquals(JsonNull, body["sale_price_minor_units"])
        assertEquals(JsonNull, body["sale_end_date"])
        assertEquals("vat-low", body["vat_code_id"]!!.jsonPrimitive.content, "the VAT code stays")
    }

    @Test
    fun aSkuWithoutBarcodeSendsNone() {
        val noBarcode = JsonObject(sku + ("barcode" to JsonNull))
        assertFalse("barcode" in priceChange(noBarcode, 499, null, null).body!!.keys)
    }

    @Test
    fun priceProblems() {
        assertEquals(PriceProblem.Missing, priceProblem(null, null, null))
        assertEquals(PriceProblem.SaleAbovePrice, priceProblem(100, 101, null))
        assertEquals(PriceProblem.SaleEndWithoutSale, priceProblem(100, null, "2027-01-01"))
        assertNull(priceProblem(100, 100, "2027-01-01"))
    }

    @Test
    fun aRecountOfABatchOrOfTheGeneralStock() {
        val batch = stockRequest("sku-1", StockAction.Recount("wh-1", "batch-1", 12))
        assertEquals("POST", batch.method)
        assertEquals("/inventory/skus/sku-1/recount", batch.path)
        assertEquals("""{"warehouse_id":"wh-1","batch_id":"batch-1","counted_quantity":12}""", batch.body.toString())

        val general = stockRequest("sku-1", StockAction.Recount("wh-1", null, 0))
        assertEquals("""{"warehouse_id":"wh-1","batch_id":null,"counted_quantity":0}""", general.body.toString(), "null recounts the general stock")
    }

    @Test
    fun stockIntoAnExistingBatchOrANewOne() {
        val existing = stockRequest("sku-1", StockAction.AddToBatch("wh-1", "batch-1", 5))
        assertEquals("/inventory/skus/sku-1/receive", existing.path)
        assertEquals("""{"warehouse_id":"wh-1","quantity":5,"batch_id":"batch-1"}""", existing.body.toString())

        val fresh = stockRequest("sku-1", StockAction.NewBatch("wh-1", " L-77 ", "2027-03-01", 24))
        assertEquals("/inventory/skus/sku-1/receive", fresh.path)
        assertEquals(
            """{"warehouse_id":"wh-1","quantity":24,"lot_number":"L-77","expiry_date":"2027-03-01"}""",
            fresh.body.toString(),
            "no batch_id: the server creates the batch and books its stock at once",
        )
        assertEquals(JsonNull, stockRequest("sku-1", StockAction.NewBatch("wh-1", "", null, 1)).body!!["expiry_date"])
    }

    @Test
    fun stockIntoTheGeneralStockIsAReceiptMovement() {
        val request = stockRequest("sku-1", StockAction.AddToGeneral("wh-1", 6))
        assertEquals("POST", request.method)
        assertEquals("/inventory/skus/sku-1/movements", request.path, "receive would make a new batch")
        assertEquals("""{"warehouse_id":"wh-1","batch_id":null,"type":"receipt","quantity_delta":6}""", request.body.toString())
    }

    @Test
    fun removingStockWritesItOffWithItsReason() {
        val damaged = stockRequest("sku-1", StockAction.Remove("wh-1", "batch-1", 2, RemoveReason.Damaged, available = 12))
        assertEquals("POST", damaged.method)
        assertEquals("/inventory/skus/sku-1/mark-damaged-lost", damaged.path)
        assertEquals("""{"warehouse_id":"wh-1","batch_id":"batch-1","quantity":2,"type":"damaged","reason":"Damaged"}""", damaged.body.toString())

        val expired = stockRequest("sku-1", StockAction.Remove("wh-1", null, 1, RemoveReason.Expired, available = 4)).body!!
        assertEquals(JsonNull, expired["batch_id"], "null writes off general stock")
        assertEquals("lost", expired["type"]!!.jsonPrimitive.content, "expired goods thrown away are lost")
        assertEquals("Expired", expired["reason"]!!.jsonPrimitive.content)
        assertEquals("lost", stockRequest("sku-1", StockAction.Remove("wh-1", null, 1, RemoveReason.Lost, 4)).body!!["type"]!!.jsonPrimitive.content)
    }

    @Test
    fun aRowOffersWhatTheRoleMayDo() {
        val general = Batch(warehouseId = "wh-1", quantity = 4, general = true)
        val batch = Batch("b-1", "wh-1", "L-1", "2027-01-05", 12)
        val all = com.commerceos.mobile.home.Abilities(recount = true, receive = true, addGeneral = true, remove = true)
        assertEquals(listOf(RowAction.Add, RowAction.Remove, RowAction.Recount), rowActions(batch, all))
        assertEquals(listOf(RowAction.Add, RowAction.Remove, RowAction.Recount), rowActions(general, all))

        val staff = com.commerceos.mobile.home.Abilities(receive = true)
        assertEquals(listOf(RowAction.Add), rowActions(batch, staff), "receiving into a batch is open to every role")
        assertEquals(emptyList(), rowActions(general, staff), "booking into the general stock needs its rule")
        assertEquals(listOf(RowAction.Recount), rowActions(general, com.commerceos.mobile.home.Abilities(recount = true)))
    }

    @Test
    fun aRowActionBecomesItsRequest() {
        val general = Batch(warehouseId = "wh-1", quantity = 4, general = true)
        val batch = Batch("b-1", "wh-1", "L-1", "2027-01-05", 12)
        assertEquals(StockAction.AddToBatch("wh-1", "b-1", 3), stockActionFor(batch, RowAction.Add, 3, null))
        assertEquals(StockAction.AddToGeneral("wh-1", 3), stockActionFor(general, RowAction.Add, 3, null))
        assertEquals(StockAction.Remove("wh-1", "b-1", 2, RemoveReason.Lost, 12), stockActionFor(batch, RowAction.Remove, 2, RemoveReason.Lost))
        assertEquals(StockAction.Remove("wh-1", null, 2, RemoveReason.Damaged, 4), stockActionFor(general, RowAction.Remove, 2, null), "damaged unless chosen")
        assertEquals(StockAction.Recount("wh-1", null, 9), stockActionFor(general, RowAction.Recount, 9, null))
        assertEquals(StockAction.Recount("wh-1", "b-1", 0), stockActionFor(batch, RowAction.Recount, 0, null))
    }

    @Test
    fun whatARowHoldsAfterTheChange() {
        val batch = Batch("b-1", "wh-1", "L-1", "2027-01-05", 12)
        assertEquals(15, quantityAfter(batch, RowAction.Add, 3))
        assertEquals(10, quantityAfter(batch, RowAction.Remove, 2))
        assertEquals(7, quantityAfter(batch, RowAction.Recount, 7))
    }

    @Test
    fun stockProblems() {
        val valid = { d: String -> d == "2027-03-01" }
        assertEquals(StockProblem.NoWarehouse, stockProblem(StockAction.NewBatch("", "L", null, 1), valid))
        assertEquals(StockProblem.Quantity, stockProblem(StockAction.AddToBatch("w", "b", 0), valid))
        assertEquals(StockProblem.Quantity, stockProblem(StockAction.Recount("w", null, -1), valid))
        assertNull(stockProblem(StockAction.Recount("w", null, 0), valid), "counting none is a count")
        assertEquals(StockProblem.Expiry, stockProblem(StockAction.NewBatch("w", "L", "31-12-2027", 1), valid))
        assertNull(stockProblem(StockAction.NewBatch("w", "L", "2027-03-01", 1), valid))
        assertEquals(StockProblem.Quantity, stockProblem(StockAction.AddToGeneral("w", 0), valid))
        assertEquals(StockProblem.Quantity, stockProblem(StockAction.Remove("w", null, 0, RemoveReason.Lost, 4), valid))
        assertEquals(StockProblem.TooMany, stockProblem(StockAction.Remove("w", "b", 5, RemoveReason.Lost, 4), valid))
        assertNull(stockProblem(StockAction.Remove("w", "b", 4, RemoveReason.Lost, 4), valid), "all of it may go")
    }

    @Test
    fun theStockLeavesExpiredBatchesOutAndShowsTheSoonestFirst() {
        val rows = listOf(
            Batch(warehouseId = "wh-1", quantity = 4, general = true),
            Batch("b-late", "wh-1", "L2", "2027-06-01", 10),
            Batch("b-old", "wh-1", "L0", "2026-12-19", 3),
            Batch("b-none", "wh-1", "L3", null, 1),
            Batch("b-today", "wh-1", "L1", "2026-12-20", 2),
        )
        val view = stockViewOf(rows, today = "2026-12-20")
        assertEquals(listOf("b-today", "b-late", "b-none"), view.batches.map { it.id })
        assertEquals(1, view.general.size)
        assertEquals(17, view.total)
    }

    @Test
    fun aPromotionForThisSku() {
        val request = promotionRequest(
            "sku-1",
            PromotionForm("Winter deal", DiscountType.Percentage, 1250, "2026-12-21", "2027-01-05", active = true),
            offsetOf = { if (it.startsWith("2026")) 3600 else -10800 },
        )
        assertEquals("POST", request.method)
        assertEquals("/promotions", request.path)
        assertEquals(
            """{"name":"Winter deal","type":"percentage","starts_at":"2026-12-21T00:00:00+01:00","ends_at":"2027-01-05T23:59:59-03:00",""" +
                """"status":"active","lines":[{"sku_id":"sku-1","discount_type":"percentage","discount_value":1250}]}""",
            request.body.toString(),
        )
        val draft = promotionRequest("sku-1", PromotionForm(" Sale ", DiscountType.FixedPrice, 299, "2026-12-21", null, active = false)) { 0 }.body!!
        assertEquals("draft", draft["status"]!!.jsonPrimitive.content)
        assertEquals(JsonNull, draft["ends_at"])
        assertEquals("Sale", draft["name"]!!.jsonPrimitive.content)
    }

    @Test
    fun promotionProblems() {
        val ok = PromotionForm("Deal", DiscountType.FixedAmount, 100, "2026-12-21", null, true)
        val valid = { d: String -> d.length == 10 }
        assertNull(promotionProblem(ok, valid))
        assertEquals(PromotionProblem.Name, promotionProblem(ok.copy(name = " "), valid))
        assertEquals(PromotionProblem.Value, promotionProblem(ok.copy(value = 0), valid))
        assertEquals(PromotionProblem.Value, promotionProblem(ok.copy(type = DiscountType.Percentage, value = 10_001), valid))
        assertEquals(PromotionProblem.Dates, promotionProblem(ok.copy(endsOn = "2026-12-20"), valid))
    }

    @Test
    fun amountsAsPeopleTypeThem() {
        assertEquals(499, parseMoney("4,99"))
        assertEquals(499, parseMoney("4.99"))
        assertEquals(490, parseMoney("4,9"))
        assertEquals(400, parseMoney("4"))
        assertEquals(123450, parseMoney("1.234,50"))
        assertEquals(123450, parseMoney("1,234.50"))
        assertEquals(1200, parseMoney("€ 12"))
        assertNull(parseMoney("abc"))
        assertNull(parseMoney(""))
        assertEquals(1250, parsePercent("12,5"))
        assertEquals(1000, parsePercent("10 %"))
        assertNull(parsePercent("ten"))
        assertEquals(12, parseCount(" 12 "))
        assertNull(parseCount("1.5"))
    }

    @Test
    fun aScanIsLookedUpAsReadThenInItsOtherSpelling() {
        assertEquals(listOf("0012345678905", "012345678905"), scanCandidates("0012345678905"))
        assertEquals(listOf("012345678905", "0012345678905"), scanCandidates("012345678905"))
        assertEquals(listOf("8712345678906"), scanCandidates("8712345678906"))
        assertEquals(listOf("https://evil.example.com"), scanCandidates(" https://evil.example.com "), "any text is only a lookup")
        assertTrue(scanCandidates("  ").isEmpty())
    }
}
