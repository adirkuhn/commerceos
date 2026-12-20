package com.commerceos.mobile.auth

import com.commerceos.mobile.FakeServer
import com.commerceos.mobile.MemoryStore
import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.CommerceApi
import com.commerceos.mobile.api.PublicApi
import com.commerceos.mobile.api.SignedOut
import com.commerceos.mobile.bearer
import com.commerceos.mobile.connect.ServerAddress
import com.commerceos.mobile.json
import com.commerceos.mobile.text
import io.ktor.http.HttpStatusCode
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SessionRefreshTest {
    private val server = ServerAddress.parse("https://api.example.com")!!
    private val store = MemoryStore()
    private val credentials = Credentials(store)
    private val today = """{"data":{"to_pick":1,"to_pack":2,"stock_issues":0,"unmatched_skus":0,"expiring_batches":0,"expired_batches":0,"ship_today":0},"error":null}"""

    private suspend fun signedIn() {
        credentials.saveServer(server)
        credentials.saveDevice(Device("dev-1", "device-secret", "Sam", "Example shop"))
    }

    /** A server whose valid access token is [valid]; /iam/devices/session answers [session]. */
    private fun fakeServer(valid: String, session: () -> Pair<HttpStatusCode, String>) = FakeServer { request ->
        when (request.url.encodedPath) {
            "/api/v1/iam/devices/session" -> {
                assertTrue("\"device_token\":\"device-secret\"" in request.text())
                val (status, body) = session()
                json(body, status)
            }
            "/api/v1/dashboard/today" ->
                if (request.bearer() == valid) json(today)
                else json("""{"data":null,"error":{"code":"UNAUTHORIZED","message":"token expired"}}""", HttpStatusCode.Unauthorized)
            else -> error("unexpected ${request.url}")
        }
    }

    @Test
    fun aRejectedTokenIsRefreshedThroughTheDeviceTokenAndTheCallTriedAgain() = runTest {
        signedIn()
        val fake = fakeServer("new") { HttpStatusCode.OK to """{"data":{"access_token":"new","access_expires_at":"2030-01-01T00:00:00Z"}}""" }
        val auth = Authenticator(PublicApi(fake.http), credentials)
        auth.use("old")

        val queue = CommerceApi(fake.http, server, auth).today()

        assertEquals(2, queue.toPack)
        assertEquals(1, fake.count("/api/v1/iam/devices/session"))
        assertEquals(listOf("old", "new"), fake.requests.filter { it.url.encodedPath == "/api/v1/dashboard/today" }.map { it.bearer() })
    }

    @Test
    fun onStartTheFirstTokenComesFromTheDeviceToken() = runTest {
        signedIn()
        val fake = fakeServer("new") { HttpStatusCode.OK to """{"data":{"access_token":"new"}}""" }
        val auth = Authenticator(PublicApi(fake.http), credentials)

        CommerceApi(fake.http, server, auth).today()

        assertEquals(1, fake.count("/api/v1/iam/devices/session"))
        assertEquals(1, fake.count("/api/v1/dashboard/today"))
    }

    @Test
    fun callsRejectedTogetherRefreshOnce() = runTest {
        signedIn()
        val fake = fakeServer("new") { HttpStatusCode.OK to """{"data":{"access_token":"new"}}""" }
        val auth = Authenticator(PublicApi(fake.http), credentials)
        auth.use("old")
        val api = CommerceApi(fake.http, server, auth)

        val results = (1..3).map { async { api.today() } }.awaitAll()

        assertEquals(3, results.size)
        assertEquals(1, fake.count("/api/v1/iam/devices/session"))
    }

    @Test
    fun aRevokedDeviceSignsOutAndIsForgotten() = runTest {
        signedIn()
        val fake = fakeServer("new") {
            HttpStatusCode.Unauthorized to """{"data":null,"error":{"code":"DEVICE_REVOKED","message":"revoked"}}"""
        }
        val auth = Authenticator(PublicApi(fake.http), credentials)
        auth.use("old")

        assertFailsWith<SignedOut> { CommerceApi(fake.http, server, auth).today() }
        assertNull(credentials.device())
        assertNotNull(credentials.server())
    }

    @Test
    fun aServerThatFailsKeepsTheDevice() = runTest {
        signedIn()
        val fake = fakeServer("new") { HttpStatusCode.ServiceUnavailable to """{"data":null,"error":{"code":"UNAVAILABLE","message":"down"}}""" }
        val auth = Authenticator(PublicApi(fake.http), credentials)
        auth.use("old")

        val e = assertFailsWith<ApiException> { CommerceApi(fake.http, server, auth).today() }
        assertEquals(503, e.status)
        assertEquals("device-secret", credentials.device()?.token)
    }

    @Test
    fun withoutADeviceThePhoneIsSignedOut() = runTest {
        credentials.saveServer(server)
        val fake = fakeServer("new") { error("not asked") }
        assertFailsWith<SignedOut> { Authenticator(PublicApi(fake.http), credentials).token() }
    }
}
