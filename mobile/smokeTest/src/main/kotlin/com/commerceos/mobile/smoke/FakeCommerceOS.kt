package com.commerceos.mobile.smoke

import android.util.Base64
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.RecordedRequest
import java.util.concurrent.CopyOnWriteArrayList

/**
 * A CommerceOS server with made-up data, enough for the app to connect,
 * sign in and fill the home screen: GET /mobile/config, the device login
 * and the figures the home screen reads.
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
            "/api/v1/dashboard/today" -> """{"to_pick":4,"to_pack":7,"ship_today":3,"stock_issues":1}"""
            "/api/v1/packing-queue" -> """{"total":7,"counts":{"regular":5,"frozen":2}}"""
            "/api/v1/settings/modules" -> """[{"id":"financial","enabled":true}]"""
            "/api/v1/iam/me/permissions" -> """{"permissions":[]}"""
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

        /** A token shaped like the server's: the app only reads its role claim. */
        val ACCESS_TOKEN = listOf("""{"alg":"none"}""", """{"role":"owner"}""", "signature")
            .joinToString(".") { Base64.encodeToString(it.toByteArray(), Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING) }
    }
}
