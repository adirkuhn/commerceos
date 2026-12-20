package com.commerceos.mobile.connect

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ServerAddressTest {
    private fun url(input: String) = ServerAddress.parse(input)?.url

    @Test
    fun aBareHostIsHttps() {
        assertEquals("https://api.example.com", url("api.example.com"))
        assertEquals("https://api.example.com/api/v1", ServerAddress.parse("api.example.com")?.api)
    }

    @Test
    fun keepsTheSchemePortAndPath() {
        assertEquals("http://192.168.1.10:8080", url("http://192.168.1.10:8080"))
        assertEquals("https://example.com/shop", url("https://example.com/shop/"))
        assertFalse(ServerAddress.parse("http://192.168.1.10:8080")!!.encrypted)
        assertTrue(ServerAddress.parse("example.com")!!.encrypted)
    }

    @Test
    fun tidiesWhatPeopleType() {
        assertEquals("https://api.example.com", url("  API.Example.COM/  "))
        assertEquals("https://api.example.com", url("https://api.example.com:443"))
        assertEquals("http://api.example.com", url("http://api.example.com:80"))
        // The API's own address is the server too.
        assertEquals("https://api.example.com", url("https://api.example.com/api/v1/"))
        assertEquals("http://[::1]:8080", url("http://[::1]:8080"))
    }

    @Test
    fun refusesWhatIsNoAddress() {
        listOf(
            "", "   ", "api example.com", "ftp://example.com", "https://", "https://user:pw@example.com",
            "https://example.com/?a=1", "https://example.com/#x", "https://exa_mple.com", "https://example.com:0",
            "https://example.com:99999", "https://example.com:abc", "https://-bad.example.com", "https://example..com",
        ).forEach { assertNull(ServerAddress.parse(it), "should refuse '$it'") }
    }

    @Test
    fun readsTheAdminsConnectLink() {
        assertEquals("https://api.example.com", url("commerceos://connect?server=https%3A%2F%2Fapi.example.com"))
        assertEquals("http://10.0.0.5:8080", url("commerceos://connect?x=1&server=http%3A%2F%2F10.0.0.5%3A8080%2F"))
    }

    @Test
    fun refusesOtherLinks() {
        assertNull(ServerAddress.parse("commerceos://connect"))
        assertNull(ServerAddress.parse("commerceos://connect?server="))
        assertNull(ServerAddress.parse("commerceos://other?server=https%3A%2F%2Fapi.example.com"))
        // The link must name the scheme: a bare host could be anything.
        assertNull(ServerAddress.parse("commerceos://connect?server=api.example.com"))
        assertNull(ServerAddress.parse("commerceos://connect?server=javascript%3Aalert(1)"))
    }

    /** A QR code must be the admin's connect link, or a full http(s) address; typing keeps the looser parse. */
    @Test
    fun aScannedCodeMustBeAConnectLinkOrAWebAddress() {
        assertEquals("https://api.example.com", ServerAddress.scanned("commerceos://connect?server=https%3A%2F%2Fapi.example.com")?.url)
        assertEquals("https://api.example.com", ServerAddress.scanned("https://api.example.com/")?.url)
        assertEquals("http://10.0.0.5:8080", ServerAddress.scanned("HTTP://10.0.0.5:8080")?.url)
        listOf(
            // The web scanner's pairing token: a bare word that would pass as a host name when typed.
            "j-nVX8WcoQhMWzdgmU-0kg",
            "api.example.com",
            "commerceos://auth?code=x",
            "WIFI:S:shop;T:WPA;P:secret;;",
            "",
        ).forEach { assertNull(ServerAddress.scanned(it), "should refuse '$it'") }
        // Typed, a bare host still works.
        assertEquals("https://api.example.com", url("api.example.com"))
    }

    @Test
    fun readsTheLoginRedirect() {
        assertEquals(AuthRedirect.Code("a b"), AuthRedirect.parse("commerceos://auth?code=a%20b"))
        assertEquals(AuthRedirect.Failed, AuthRedirect.parse("commerceos://auth?error=access_denied"))
        assertEquals(AuthRedirect.Cancelled, AuthRedirect.parse("commerceos://auth?error=cancelled"))
        assertEquals(AuthRedirect.Cancelled, AuthRedirect.parse(AuthRedirect.CANCELLED))
        assertNull(AuthRedirect.parse("https://evil.example.com/auth?error=cancelled"))
        assertEquals(AuthRedirect.Failed, AuthRedirect.parse("commerceos://auth?code="))
        assertNull(AuthRedirect.parse("commerceos://connect?server=https%3A%2F%2Fapi.example.com"))
        assertNull(AuthRedirect.parse("https://evil.example.com/auth?code=x"))
    }
}
