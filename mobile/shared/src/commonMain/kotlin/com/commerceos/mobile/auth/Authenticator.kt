package com.commerceos.mobile.auth

import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.PublicApi
import com.commerceos.mobile.api.SignedOut
import com.commerceos.mobile.connect.ServerAddress
import com.commerceos.mobile.platform.SecretStore
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** The device this phone signed in as. [token] never expires; only revoking it on the server ends it. */
data class Device(val id: String, val token: String, val userName: String, val tenantName: String)

/** Keeps the server, the device and a login in progress between launches, in the secret store. */
class Credentials(private val store: SecretStore) {
    suspend fun server(): ServerAddress? = store.get(SERVER)?.let(ServerAddress::parse)

    suspend fun saveServer(server: ServerAddress?) = store.put(SERVER, server?.url)

    suspend fun device(): Device? {
        val id = store.get(DEVICE_ID) ?: return null
        val token = store.get(DEVICE_TOKEN) ?: return null
        return Device(id, token, store.get(USER_NAME).orEmpty(), store.get(TENANT_NAME).orEmpty())
    }

    /** Saves the device, or forgets it with null. */
    suspend fun saveDevice(device: Device?) {
        store.put(DEVICE_TOKEN, device?.token)
        store.put(DEVICE_ID, device?.id)
        store.put(USER_NAME, device?.userName)
        store.put(TENANT_NAME, device?.tenantName)
    }

    /** The PKCE verifier of a browser login under way: kept so it survives the app being stopped meanwhile. */
    suspend fun pendingVerifier(): String? = store.get(VERIFIER)

    suspend fun savePendingVerifier(verifier: String?) = store.put(VERIFIER, verifier)

    private companion object {
        const val SERVER = "server"
        const val DEVICE_ID = "device_id"
        const val DEVICE_TOKEN = "device_token"
        const val USER_NAME = "user_name"
        const val TENANT_NAME = "tenant_name"
        const val VERIFIER = "pending_verifier"
    }
}

/**
 * Holds the short-lived access token and gets a new one from the device
 * token: when the app starts and whenever the server answers 401. Only a
 * 401 from /iam/devices/session (DEVICE_REVOKED) signs the phone out; an
 * unreachable server keeps the device for later.
 */
class Authenticator(private val api: PublicApi, private val credentials: Credentials) {
    private val mutex = Mutex()
    private var access: String? = null

    /** The current access token, fetching one when there is none yet. */
    suspend fun token(): String = access ?: refresh(stale = null)

    /** Sets the token a sign-in just got, or clears it on sign-out. */
    fun use(token: String?) {
        access = token
    }

    /**
     * A fresh access token. [stale] is the token the server just turned
     * down: when another call has already replaced it, that one is used and
     * the server is not asked again.
     */
    suspend fun refresh(stale: String?): String = mutex.withLock {
        val current = access
        if (current != null && current != stale) return current
        val server = credentials.server() ?: throw SignedOut()
        val device = credentials.device() ?: throw SignedOut()
        val grant = try {
            api.session(server, device.token)
        } catch (e: ApiException) {
            if (e.status == 401) {
                access = null
                credentials.saveDevice(null)
                throw SignedOut()
            }
            throw e
        }
        access = grant.accessToken
        grant.accessToken
    }
}
