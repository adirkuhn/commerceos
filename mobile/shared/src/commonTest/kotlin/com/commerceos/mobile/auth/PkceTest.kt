package com.commerceos.mobile.auth

import io.ktor.http.Url
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

class PkceTest {
    @Test
    fun theChallengeIsTheVerifiersSha256InBase64UrlWithoutPadding() {
        // Checked against Python: base64.urlsafe_b64encode(hashlib.sha256(v.encode()).digest()).rstrip(b'=')
        val pkce = Pkce.create { size -> ByteArray(size) { it.toByte() } }
        assertEquals("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8", pkce.verifier)
        assertEquals("6oZqdX5MOLq_qBJ8vppAnT4fk6AP8UiP9zX8-Rev_9A", pkce.challenge)
    }

    @Test
    fun aVerifierIs32RandomBytesIn43Characters() {
        val a = Pkce.create()
        val b = Pkce.create()
        assertEquals(43, a.verifier.length)
        assertTrue(a.verifier.all { it.isLetterOrDigit() || it == '-' || it == '_' })
        assertNotEquals(a.verifier, b.verifier)
    }

    @Test
    fun theLoginPageGetsTheChallengeTheDeviceAndTheRedirect() {
        val url = Url(loginPageUrl("https://admin.example.com/mobile-login", "abc-_", "Pixel 9 & co"))
        assertEquals("admin.example.com", url.host)
        assertEquals("/mobile-login", url.encodedPath)
        assertEquals("abc-_", url.parameters["challenge"])
        assertEquals("Pixel 9 & co", url.parameters["device_name"])
        assertEquals("commerceos://auth", url.parameters["redirect"])
    }
}
