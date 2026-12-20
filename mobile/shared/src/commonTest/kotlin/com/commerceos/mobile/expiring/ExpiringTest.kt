package com.commerceos.mobile.expiring

import com.commerceos.mobile.FakeServer
import com.commerceos.mobile.FakeSession
import com.commerceos.mobile.MemoryStore
import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.NotCommerceOS
import com.commerceos.mobile.json
import com.commerceos.mobile.settings.LocalSettings
import com.commerceos.mobile.text
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.engine.mock.respond
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class ExpiringTest {
    @Test
    fun theTabShowsWhenSwitchedOnAndTheShopHasIt() {
        for (access in ExpiryAccess.entries) assertFalse(showExpiringTab(false, access), "switched off: hidden ($access)")
        assertTrue(showExpiringTab(true, ExpiryAccess.Available))
        assertFalse(showExpiringTab(true, ExpiryAccess.Refused))
        assertFalse(showExpiringTab(true, ExpiryAccess.Unknown), "waits for the answer, so it does not come and go")
    }

    @Test
    fun onlyARefusalHidesIt() {
        assertEquals(ExpiryAccess.Available, expiryAccessOf(null))
        assertEquals(ExpiryAccess.Refused, expiryAccessOf(ApiException(403, "FORBIDDEN", "no")))
        assertEquals(ExpiryAccess.Refused, expiryAccessOf(ApiException(404, "NOT_FOUND", "no")))
        assertEquals(ExpiryAccess.Available, expiryAccessOf(ApiException(500, "INTERNAL", "boom")), "an outage shows the error, not no tab")
        assertEquals(ExpiryAccess.Available, expiryAccessOf(RuntimeException("no network")))
        assertEquals(ExpiryAccess.Available, expiryAccessOf(NotCommerceOS(404)), "a proxy's 404 page is an outage")
    }

    @Test
    fun theSwitchIsOnUntilTurnedOff() = runTest {
        val settings = LocalSettings(MemoryStore())
        assertTrue(settings.expiringTab())
        settings.setExpiringTab(false)
        assertFalse(settings.expiringTab())
        settings.setExpiringTab(true)
        assertTrue(settings.expiringTab())
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @AfterTest
    fun stop() = scope.cancel()

    @Test
    fun anEmptyListIsStillAvailableAndMarkingAsSeenSendsItsWindow() = runTest {
        var items = """[{"batch_id":"b1","lot_number":"L1","expiry_date":"2027-01-02","days_left":13,"quantity":4,"sku_id":"s1","sku_code":"APL","product_name":"Apples"}]"""
        val server = FakeServer { request ->
            when (request.url.encodedPath) {
                "/api/v1/inventory/batches/close-to-expiry" ->
                    json("""{"data":{"window":{"window_days":30,"open_count":1},"windows":[{"window_days":90},{"window_days":30,"open_count":1}],"items":$items,"total":1}}""")
                "/api/v1/inventory/batches/b1/expiry-acknowledgements" -> {
                    items = "[]"
                    respondNoContent()
                }
                else -> json("""{"error":{"code":"NOT_FOUND","message":"no"}}""", HttpStatusCode.NotFound)
            }
        }
        val model = ExpiringModel(FakeSession(server), scope)
        model.refresh()
        val loaded = withTimeout(5_000) { model.state.first { it.list != null && !it.loading } }
        assertEquals(ExpiryAccess.Available, loaded.access)
        assertEquals(30, loaded.window)

        model.acknowledge("b1")
        val after = withTimeout(5_000) { model.state.first { it.list?.items?.isEmpty() == true && !it.loading } }
        assertEquals(ExpiryAccess.Available, after.access, "nothing expiring keeps the tab")
        val ack = server.requests.first { it.method == HttpMethod.Post }
        assertEquals("""{"window_days":30}""", ack.text())
    }

    @Test
    fun aForbiddenListHidesTheTab() = runTest {
        val server = FakeServer { json("""{"error":{"code":"FORBIDDEN","message":"no"}}""", HttpStatusCode.Forbidden) }
        val model = ExpiringModel(FakeSession(server), scope)
        model.refresh()
        assertEquals(ExpiryAccess.Refused, withTimeout(5_000) { model.state.first { it.access != ExpiryAccess.Unknown } }.access)
    }
}

private fun MockRequestHandleScope.respondNoContent() = respond("", HttpStatusCode.NoContent)
