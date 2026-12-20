package com.commerceos.mobile.home

import com.commerceos.mobile.api.ModuleState
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.io.encoding.Base64

/** The rule the server's role guard needs for POST /incoming-documents (frontend/src/auth/actionRules.json, incoming.upload). */
const val INCOMING_UPLOAD_RULE = "finance.incoming_documents.create"

/** The role the admin only lets read, unless an owner grants it rules (frontend/src/auth/roles.ts). */
const val READ_ONLY_ROLE = "customer_user"

/**
 * Whether to offer sending documents to Incoming. Incoming belongs to the
 * financial module; every role but customer_user may upload, a customer_user
 * only when its groups hold the rule (GET /iam/me/permissions), as the
 * admin's useCanWrite decides. The server enforces; this only hides what
 * would be refused.
 */
fun canUseIncoming(role: String?, permissions: List<String>?, modules: List<ModuleState>?): Boolean {
    val financial = modules?.firstOrNull { it.id == "financial" }?.enabled ?: false
    if (!financial) return false
    if (role != READ_ONLY_ROLE) return role != null
    return permissions?.contains(INCOMING_UPLOAD_RULE) == true
}

/**
 * The role in an access token's claims. The token is minted from the user's
 * current role, so this follows role changes; it is not checked here (the
 * server checks every call), only read.
 */
fun roleOf(accessToken: String): String? {
    val payload = accessToken.split('.').getOrNull(1) ?: return null
    return runCatching {
        val bytes = Base64.UrlSafe.withPadding(Base64.PaddingOption.ABSENT_OPTIONAL).decode(payload)
        val claims = Json.parseToJsonElement(bytes.decodeToString()) as JsonObject
        claims["role"]?.jsonPrimitive?.content
    }.getOrNull()
}

/** Whether [version] is at least [minimum]; numbers compared part by part (1.10 > 1.9). An empty minimum allows all. */
fun isAtLeast(version: String, minimum: String): Boolean {
    if (minimum.isBlank()) return true
    val a = version.split('.', '-').map { it.toIntOrNull() ?: 0 }
    val b = minimum.split('.', '-').map { it.toIntOrNull() ?: 0 }
    for (i in 0 until maxOf(a.size, b.size)) {
        val x = a.getOrElse(i) { 0 }
        val y = b.getOrElse(i) { 0 }
        if (x != y) return x > y
    }
    return true
}
