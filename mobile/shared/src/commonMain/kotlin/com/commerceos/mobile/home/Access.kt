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

/**
 * The rules the server's role guard needs for what the app can change
 * (backend/cmd/api/testdata/route_rules.golden). Receiving stock is open
 * to every role (staff), like the scanner's booking.
 */
object Rules {
    const val CHANGE_PRICE = "pms.skus.update"
    const val RECOUNT = "wms.skus.recount"
    /** Booking received goods into the general (un-lotted) stock: POST …/movements. */
    const val ADD_MOVEMENT = "wms.sku_movements.create"
    const val MARK_DAMAGED_LOST = "wms.skus.mark_damaged_lost"
    const val ACKNOWLEDGE_EXPIRY = "wms.batch_expiry_acknowledgements.create"
    const val CREATE_PROMOTION = "marketing.promotions.create"
}

/** What the signed-in user may see and do on the phone; the server still checks every call. */
data class Abilities(
    val upload: Boolean = false,
    val orders: Boolean = false,
    val products: Boolean = false,
    val changePrice: Boolean = false,
    val recount: Boolean = false,
    val receive: Boolean = false,
    val promote: Boolean = false,
    val acknowledgeExpiry: Boolean = false,
    /** Add received goods to the general stock (a batch takes them through receive, open to all). */
    val addGeneral: Boolean = false,
    /** Write stock off as damaged, lost or expired. */
    val remove: Boolean = false,
)

/**
 * Who may do what, as the admin's useCanWrite decides it: every role but
 * customer_user may write, a customer_user only what its groups hold
 * (GET /iam/me/permissions). A module that is off hides what belongs to
 * it; a module the answer leaves out, or all when it could not be read, counts as it starts
 * (backend/domain/settings/modules.go).
 */
fun abilitiesOf(role: String?, permissions: List<String>?, modules: List<ModuleState>?): Abilities {
    if (role == null) return Abilities()
    fun on(id: String, default: Boolean) = modules?.firstOrNull { it.id == id }?.enabled ?: default
    fun may(rule: String) = role != READ_ONLY_ROLE || permissions?.contains(rule) == true
    val catalog = on("catalog", true)
    val warehouse = on("warehouse", true)
    return Abilities(
        upload = canUseIncoming(role, permissions, modules),
        orders = warehouse,
        products = catalog,
        changePrice = catalog && may(Rules.CHANGE_PRICE),
        recount = catalog && warehouse && may(Rules.RECOUNT),
        receive = catalog && warehouse,
        promote = catalog && on("marketing", true) && may(Rules.CREATE_PROMOTION),
        acknowledgeExpiry = warehouse && may(Rules.ACKNOWLEDGE_EXPIRY),
        addGeneral = catalog && warehouse && may(Rules.ADD_MOVEMENT),
        remove = catalog && warehouse && may(Rules.MARK_DAMAGED_LOST),
    )
}
