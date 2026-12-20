package com.commerceos.mobile.connect

import io.ktor.http.decodeURLQueryComponent

/**
 * The address of a CommerceOS server's API, such as https://api.example.com:
 * typed in by hand or read from the QR code the admin shows under
 * Settings > Account > Mobile app (commerceos://connect?server=...).
 */
@ConsistentCopyVisibility
data class ServerAddress private constructor(val url: String) {
    /** Whether the connection is encrypted; plain http is only for servers on a home or office network. */
    val encrypted: Boolean get() = url.startsWith("https://")

    /** The base every API path hangs off. */
    val api: String get() = "$url/api/v1"

    companion object {
        const val SCHEME = "commerceos"
        private const val LINK = "$SCHEME://connect"
        private val LABEL = Regex("[a-z0-9]([a-z0-9-]*[a-z0-9])?")

        /** The server address in input, or null when it holds none. */
        fun parse(input: String): ServerAddress? {
            val text = input.trim()
            if (text.isEmpty() || text.any { it.isWhitespace() }) return null
            if (text.startsWith("$SCHEME:", ignoreCase = true)) return fromLink(text)
            val withScheme = if ("://" in text) text else "https://$text"
            val scheme = withScheme.substringBefore("://").lowercase()
            if (scheme != "http" && scheme != "https") return null
            val rest = withScheme.substringAfter("://")
            // No user, query or fragment: an address is only where the server is.
            if ('@' in rest || '?' in rest || '#' in rest) return null
            val authority = rest.substringBefore('/')
            val (host, port) = hostAndPort(authority) ?: return null
            var path = if ('/' in rest) "/" + rest.substringAfter('/') else ""
            path = path.trimEnd('/')
            // The address of the API itself is fine too.
            if (path.endsWith("/api/v1")) path = path.removeSuffix("/api/v1")
            if ("//" in path) return null
            val defaultPort = if (scheme == "https") 443 else 80
            val shownPort = if (port == null || port == defaultPort) "" else ":$port"
            return ServerAddress("$scheme://$host$shownPort$path")
        }

        /**
         * The server in a scanned QR code: the admin's connect link, or a full
         * http(s) address. Anything else (such as the web scanner's pairing
         * code) is not the app's code, even if it would pass as a typed host.
         */
        fun scanned(text: String): ServerAddress? {
            val code = text.trim()
            val scheme = code.substringBefore("://", "").lowercase()
            if (scheme != "http" && scheme != "https" && !code.startsWith("$LINK?", ignoreCase = true)) return null
            return parse(code)
        }

        private fun hostAndPort(authority: String): Pair<String, Int?>? {
            val host: String
            val portText: String?
            if (authority.startsWith("[")) {
                val end = authority.indexOf(']')
                if (end < 0) return null
                host = authority.substring(0, end + 1).lowercase()
                if (!host.drop(1).dropLast(1).all { it.isDigit() || it in 'a'..'f' || it == ':' || it == '.' }) return null
                val after = authority.substring(end + 1)
                portText = when {
                    after.isEmpty() -> null
                    after.startsWith(":") -> after.drop(1)
                    else -> return null
                }
            } else {
                if (authority.count { it == ':' } > 1) return null
                host = authority.substringBefore(':').lowercase()
                portText = if (':' in authority) authority.substringAfter(':') else null
                if (host.isEmpty() || host.length > 253) return null
                if (!host.split('.').all { LABEL.matches(it) }) return null
            }
            val port = portText?.let { p ->
                if (p.isEmpty() || p.length > 5 || !p.all { it.isDigit() }) return null
                p.toInt().takeIf { it in 1..65535 } ?: return null
            }
            return host to port
        }

        private fun fromLink(text: String): ServerAddress? {
            val base = text.substringBefore('?')
            val query = text.substringAfter('?', "")
            if (!base.equals(LINK, ignoreCase = true) || query.isEmpty()) return null
            val server = query.split('&')
                .map { it.split('=', limit = 2) }
                .firstOrNull { it[0] == "server" && it.size == 2 }
                ?.let { runCatching { it[1].decodeURLQueryComponent(plusIsSpace = true) }.getOrNull() }
                ?: return null
            if (!server.startsWith("http://") && !server.startsWith("https://")) return null
            return parse(server)
        }
    }
}

/** What the browser login hands back on commerceos://auth. */
sealed interface AuthRedirect {
    data class Code(val code: String) : AuthRedirect
    /** The user gave up on the login page (its Cancel): commerceos://auth?error=cancelled. */
    data object Cancelled : AuthRedirect
    /** The login page sent another error back, or the link holds no code. */
    data object Failed : AuthRedirect

    companion object {
        /** What the login page sends when the user cancels; also used when they close the browser sheet. */
        const val CANCELLED = "${ServerAddress.SCHEME}://auth?error=cancelled"

        /** The redirect in link, or null when link is not a commerceos://auth link. */
        fun parse(link: String): AuthRedirect? {
            val base = link.substringBefore('?')
            if (!base.equals("${ServerAddress.SCHEME}://auth", ignoreCase = true)) return null
            val params = link.substringAfter('?', "").split('&')
                .map { it.split('=', limit = 2) }
            fun param(name: String) = params.firstOrNull { it[0] == name && it.size == 2 }
                ?.let { runCatching { it[1].decodeURLQueryComponent() }.getOrNull() }
                ?.takeIf { it.isNotBlank() }
            val code = param("code")
            return when {
                code != null -> Code(code)
                param("error") == "cancelled" -> Cancelled
                else -> Failed
            }
        }
    }
}
