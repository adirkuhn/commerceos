package com.commerceos.mobile.auth

import com.commerceos.mobile.platform.secureRandomBytes
import io.ktor.http.URLBuilder
import org.kotlincrypto.hash.sha2.SHA256
import kotlin.io.encoding.Base64

/**
 * The proof that the app that started a browser login is the one that
 * finishes it (RFC 7636, S256): the browser only ever sees [challenge];
 * [verifier] stays on the phone until the code is exchanged.
 */
class Pkce(val verifier: String) {
    val challenge: String = base64Url(SHA256().digest(verifier.encodeToByteArray()))

    companion object {
        /** A new verifier: 32 random bytes, 43 characters. */
        fun create(random: (Int) -> ByteArray = ::secureRandomBytes): Pkce = Pkce(base64Url(random(32)))
    }
}

private val urlSafe = Base64.UrlSafe.withPadding(Base64.PaddingOption.ABSENT)

/** base64url without padding. */
fun base64Url(bytes: ByteArray): String = urlSafe.encode(bytes)

/** The address the browser opens: the server's login page with the challenge and where to come back to. */
fun loginPageUrl(loginUrl: String, challenge: String, deviceName: String): String =
    URLBuilder(loginUrl).apply {
        parameters.append("challenge", challenge)
        parameters.append("device_name", deviceName)
        parameters.append("redirect", REDIRECT)
    }.buildString()

const val REDIRECT = "commerceos://auth"
