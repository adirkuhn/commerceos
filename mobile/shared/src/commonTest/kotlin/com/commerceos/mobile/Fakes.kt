package com.commerceos.mobile

import com.commerceos.mobile.platform.SecretStore
import io.ktor.client.HttpClient
import io.ktor.client.engine.mock.MockEngine
import io.ktor.client.engine.mock.MockRequestHandleScope
import io.ktor.client.engine.mock.respond
import io.ktor.client.request.HttpRequestData
import io.ktor.client.request.HttpResponseData
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpStatusCode
import io.ktor.http.content.TextContent
import io.ktor.http.headersOf

/** A secret store in memory. */
class MemoryStore : SecretStore {
    val values = mutableMapOf<String, String>()
    override suspend fun get(key: String): String? = values[key]
    override suspend fun put(key: String, value: String?) {
        if (value == null) values.remove(key) else values[key] = value
    }
}

/** A fake server: [handle] answers each request; every request is kept in [requests]. */
class FakeServer(private val handle: MockRequestHandleScope.(HttpRequestData) -> HttpResponseData) {
    val requests = mutableListOf<HttpRequestData>()
    val http = HttpClient(MockEngine { request ->
        requests += request
        handle(request)
    })

    fun count(path: String) = requests.count { it.url.encodedPath == path }
}

fun MockRequestHandleScope.json(body: String, status: HttpStatusCode = HttpStatusCode.OK) =
    respond(body, status, headersOf(HttpHeaders.ContentType, "application/json"))

fun HttpRequestData.bearer(): String? = headers[HttpHeaders.Authorization]?.removePrefix("Bearer ")

fun HttpRequestData.text(): String = (body as? TextContent)?.text.orEmpty()

/** A signed-in session against a fake server, for the tabs' models. */
class FakeSession(server: FakeServer) : com.commerceos.mobile.app.Session {
    private val api = com.commerceos.mobile.api.CommerceApi(
        server.http,
        com.commerceos.mobile.connect.ServerAddress.parse("https://shop.example.com")!!,
        com.commerceos.mobile.auth.Authenticator(
            com.commerceos.mobile.api.PublicApi(server.http),
            com.commerceos.mobile.auth.Credentials(MemoryStore()),
        ).also { it.use("access-token") },
    )

    override suspend fun <T> call(block: suspend (com.commerceos.mobile.api.CommerceApi) -> T): T = block(api)
}

/** Waits on the real clock (runTest's own clock would skip the wait for the fake server's thread). */
suspend fun <T> eventually(block: suspend () -> T): T =
    kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.Default) { kotlinx.coroutines.withTimeout(10_000) { block() } }
