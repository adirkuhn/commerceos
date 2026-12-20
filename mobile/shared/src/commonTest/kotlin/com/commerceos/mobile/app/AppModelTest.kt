package com.commerceos.mobile.app

import com.commerceos.mobile.FakeServer
import com.commerceos.mobile.MemoryStore
import com.commerceos.mobile.auth.Credentials
import com.commerceos.mobile.auth.Pkce
import com.commerceos.mobile.bearer
import com.commerceos.mobile.json
import com.commerceos.mobile.outbox.Outbox
import com.commerceos.mobile.outbox.OutboxStore
import com.commerceos.mobile.outbox.QueuedUpload
import com.commerceos.mobile.text
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.api.Upload
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import io.ktor.http.Url
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class AppModelTest {
    private val store = MemoryStore()
    private val credentials = Credentials(store)
    private var exchanged: Pair<String, String>? = null

    /** An access token whose claims say an owner. */
    private val ownerToken = "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VyX2lkIjogInUxIiwgInRlbmFudF9pZCI6ICJ0MSIsICJyb2xlIjogImN1c3RvbWVyX293bmVyIn0.sig"

    private val server = FakeServer { request ->
        when (request.url.encodedPath) {
            "/api/v1/mobile/config" -> json("""{"data":{"name":"Example shop","login_url":"https://admin.example.com/mobile-login","min_app_version":"1.0.0"}}""")
            "/api/v1/iam/devices/token" -> {
                val body = Json.parseToJsonElement(request.text()).jsonObject
                exchanged = body["code"]!!.jsonPrimitive.content to body["code_verifier"]!!.jsonPrimitive.content
                json(
                    """{"data":{"device_id":"dev-1","device_token":"device-secret","access_token":"$ownerToken","access_expires_at":"2030-01-01T00:00:00Z",
                    "user":{"id":"u1","name":"","email":"","role":"customer_owner"},"tenant":{"id":"t1","name":"Example shop"}}}""",
                )
            }
            "/api/v1/dashboard/today" -> json("""{"data":{"to_pick":3,"to_pack":5,"stock_issues":1,"unmatched_skus":0,"expiring_batches":0,"expired_batches":0,"ship_today":2}}""")
            "/api/v1/packing-queue" -> json("""{"data":{"entries":[],"total":4,"counts":{"regular":4,"frozen":1}}}""")
            "/api/v1/settings/modules" -> json("""{"data":[{"id":"financial","enabled":true,"requires":[],"needed_by":[]}]}""")
            "/api/v1/iam/devices/dev-1" -> json("""{"data":null}""")
            else -> json("""{"data":null,"error":{"code":"NOT_FOUND","message":"no"}}""", HttpStatusCode.NotFound)
        }
    }

    private class NoOutbox : OutboxStore {
        override suspend fun add(kind: IncomingKind, files: List<Upload>) = Unit
        override suspend fun pending(): List<QueuedUpload> = emptyList()
        override suspend fun remove(id: String) = Unit
    }

    /**
     * The model runs on a real dispatcher: the fake server answers on its own
     * thread, and on the test's virtual clock sign-out's 5 s timeout would pass
     * before it does.
     */
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @AfterTest
    fun stop() = scope.cancel()

    @Test
    fun connectSignInThroughTheBrowserAndSignOut() = runTest {
        val model = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "Test phone", appVersion = "1.0.0")
        model.screen.first { it is Screen.Connect }

        model.connect("commerceos://connect?server=https%3A%2F%2Fapi.example.com")
        val login = model.screen.first { it is Screen.Login } as Screen.Login
        assertEquals("Example shop", login.config.name)

        val page = Url(assertNotNull(model.startSignIn()))
        assertEquals("Test phone", page.parameters["device_name"])
        model.open("commerceos://auth?code=one-time")
        val home = model.screen.first { it is Screen.Home } as Screen.Home

        // The code went back with the verifier whose challenge the browser saw.
        val (code, verifier) = assertNotNull(exchanged)
        assertEquals("one-time", code)
        assertEquals(page.parameters["challenge"], Pkce(verifier).challenge)
        assertEquals("device-secret", credentials.device()?.token)
        assertNull(credentials.pendingVerifier())
        assertEquals("Example shop", home.device.tenantName)

        val state = model.home.first { it.today != null }
        assertEquals(5, state.today?.toPack)
        assertEquals(1, state.pack?.frozen)
        assertTrue(state.canUpload)
        assertEquals(ownerToken, server.requests.first { it.url.encodedPath == "/api/v1/dashboard/today" }.bearer())

        model.signOut()
        assertIs<Screen.Login>(model.screen.first { it is Screen.Login })
        assertTrue(server.requests.any { it.method == HttpMethod.Delete && it.url.encodedPath == "/api/v1/iam/devices/dev-1" })
        assertNull(credentials.device())
    }

    @Test
    fun cancellingInTheBrowserSaysSoOnTheSignInScreen() = runTest {
        val model = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "Test phone", appVersion = "1.0.0")
        model.connect("api.example.com")
        model.screen.first { it is Screen.Login }
        assertNotNull(model.startSignIn())

        model.open("commerceos://auth?error=cancelled")

        val login = model.screen.first { it is Screen.Login && it.problem != null } as Screen.Login
        assertEquals(Problem.LoginCancelled, login.problem)
        assertNull(credentials.pendingVerifier())
        assertNull(exchanged, "nothing is sent to the server")

        // Any other error the page sends back says signing in failed.
        assertNotNull(model.startSignIn())
        model.open("commerceos://auth?error=access_denied")
        assertEquals(Problem.LoginFailed, (model.screen.first { it is Screen.Login && it.problem == Problem.LoginFailed } as Screen.Login).problem)
    }

    @Test
    fun aServerThatNeedsANewerAppSaysSo() = runTest {
        val old = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "Test phone", appVersion = "0.0.0")
        old.connect("api.example.com")
        val step = old.screen.first { it is Screen.Connect && it.problem != null } as Screen.Connect
        assertEquals(Problem.UpdateApp, step.problem)
        assertEquals("1.0.0", step.minVersion)
    }

    @Test
    fun theDeviceNameFitsWhatTheServerTakes() = runTest {
        val model = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "x".repeat(150), appVersion = "1.0.0")
        model.connect("api.example.com")
        model.screen.first { it is Screen.Login }
        assertEquals(100, Url(assertNotNull(model.startSignIn())).parameters["device_name"]?.length)
    }

    @Test
    fun aScannedCodeThatIsNotTheAppsSaysSoWithoutAskingAServer() = runTest {
        val model = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "Test phone", appVersion = "1.0.0")
        model.screen.first { it is Screen.Connect }
        model.scanned("j-nVX8WcoQhMWzdgmU-0kg")
        val step = model.screen.first { it is Screen.Connect && it.problem != null } as Screen.Connect
        assertEquals(Problem.NotAppCode, step.problem)
        assertEquals("", step.input)
        assertTrue(server.requests.isEmpty())
    }

    @Test
    fun aScannedConnectLinkConnects() = runTest {
        val model = AppModel(credentials, server.http, Outbox(NoOutbox()), scope, deviceName = "Test phone", appVersion = "1.0.0")
        model.scanned("commerceos://connect?server=https%3A%2F%2Fapi.example.com")
        val login = model.screen.first { it is Screen.Login } as Screen.Login
        assertEquals("https://api.example.com", login.server.url)
    }

    @Test
    fun everyPhotoOrFileGoesToIncomingAsEmailInSendsIt() = runTest {
        val kinds = mutableListOf<IncomingKind>()
        val store = object : OutboxStore {
            override suspend fun add(kind: IncomingKind, files: List<Upload>) {
                kinds += kind
            }
            override suspend fun pending(): List<QueuedUpload> = emptyList()
            override suspend fun remove(id: String) = Unit
        }
        val model = AppModel(credentials, server.http, Outbox(store), scope, deviceName = "Test phone", appVersion = "1.0.0")

        model.queue(listOf(Upload("scan.jpg", "image/jpeg", byteArrayOf(1)))).join()
        model.queue(listOf(Upload("bill.pdf", "application/pdf", byteArrayOf(2)))).join()

        assertEquals(listOf(IncomingKind.PurchaseInvoice, IncomingKind.PurchaseInvoice), kinds, "the server's reading proposes the real kind")
    }
}
