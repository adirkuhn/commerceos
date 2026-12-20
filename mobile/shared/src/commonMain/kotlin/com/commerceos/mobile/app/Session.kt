package com.commerceos.mobile.app

import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.CommerceApi
import com.commerceos.mobile.api.NotCommerceOS

/** Calls the API as the signed-in device; a revoked device signs the app out and the call fails with SignedOut. */
interface Session {
    suspend fun <T> call(block: suspend (CommerceApi) -> T): T
}

/** What to show for a failed call: the server's own error text, or "" when the server could not be reached or answered oddly. */
fun errorText(e: Throwable): String = (e as? ApiException)?.takeIf { it !is NotCommerceOS }?.message.orEmpty()

/** Whether a failed call means the user has no access, or the shop does not have the feature. */
fun isRefused(e: Throwable): Boolean = e is ApiException && e !is NotCommerceOS && (e.status == 403 || e.status == 404)
