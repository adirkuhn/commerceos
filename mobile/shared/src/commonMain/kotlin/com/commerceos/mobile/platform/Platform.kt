package com.commerceos.mobile.platform

import io.ktor.client.HttpClient

/** Small secrets kept in the phone's own safe: the Android Keystore or the iOS Keychain. */
interface SecretStore {
    suspend fun get(key: String): String?
    /** Saves value, or forgets the key with null. */
    suspend fun put(key: String, value: String?)
}

/** The platform's secret store: Android values sealed with a Keystore key, iOS Keychain items. */
expect class SecureStore() : SecretStore {
    override suspend fun get(key: String): String?
    override suspend fun put(key: String, value: String?)
}

/** Cryptographically strong random bytes. */
expect fun secureRandomBytes(size: Int): ByteArray

/** The phone's language as a BCP 47 tag, such as nl-NL or pt-BR. */
expect fun systemLanguage(): String

/** A name for this phone, shown in the server's list of signed-in phones. */
expect fun deviceName(): String

/** The folder the upload outbox keeps its files in; it outlives the app being closed. */
expect fun outboxDirectory(): String

/** An HTTP client on the platform's own network stack. */
expect fun httpClient(): HttpClient
