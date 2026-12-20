package com.commerceos.mobile.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** Every CommerceOS answer: {data, error}. */
@Serializable
data class Envelope<T>(val data: T? = null, val error: ErrorBody? = null)

@Serializable
data class ErrorBody(val code: String = "", val message: String = "")

/** GET /mobile/config: what the app needs before signing in. */
@Serializable
data class MobileConfig(
    val name: String = "",
    @SerialName("login_url") val loginUrl: String,
    @SerialName("min_app_version") val minAppVersion: String = "",
)

@Serializable
data class User(val id: String, val name: String = "", val email: String = "", val role: String = "")

@Serializable
data class Tenant(val id: String, val name: String = "")

/** POST /iam/devices/token: the device this phone now is, and a first access token. */
@Serializable
data class DeviceGrant(
    @SerialName("device_id") val deviceId: String,
    @SerialName("device_token") val deviceToken: String,
    @SerialName("access_token") val accessToken: String,
    @SerialName("access_expires_at") val accessExpiresAt: String = "",
    val user: User,
    val tenant: Tenant,
)

/** POST /iam/devices/session: a fresh access token for the device. */
@Serializable
data class AccessGrant(
    @SerialName("access_token") val accessToken: String,
    @SerialName("access_expires_at") val accessExpiresAt: String = "",
)

/** GET /dashboard/today: one count per work queue. */
@Serializable
data class TodayQueue(
    @SerialName("to_pick") val toPick: Long = 0,
    @SerialName("to_pack") val toPack: Long = 0,
    @SerialName("stock_issues") val stockIssues: Long = 0,
    @SerialName("unmatched_skus") val unmatchedSkus: Long = 0,
    @SerialName("expiring_batches") val expiringBatches: Long = 0,
    @SerialName("expired_batches") val expiredBatches: Long = 0,
    @SerialName("ship_today") val shipToday: Long = 0,
)

/** How many orders the regular and frozen tabs of a queue hold. */
@Serializable
data class QueueCounts(val regular: Long = 0, val frozen: Long = 0)

@Serializable
data class OrderQueue(val total: Long = 0, val counts: QueueCounts? = null)

@Serializable
data class Permissions(val permissions: List<String> = emptyList())

@Serializable
data class ModuleState(val id: String, val enabled: Boolean)

@Serializable
data class IncomingUpload(val data: IncomingDocument? = null, @SerialName("already_stored") val alreadyStored: Boolean = false)

@Serializable
data class IncomingDocument(val id: String)

/** The incoming document kinds the app sends. */
enum class IncomingKind(val wire: String) {
    PurchaseInvoice("purchase_invoice"),
    Receipt("receipt"),
    ;

    companion object {
        fun of(wire: String): IncomingKind = entries.firstOrNull { it.wire == wire } ?: PurchaseInvoice
    }
}

internal val json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
}
