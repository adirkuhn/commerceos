package com.commerceos.mobile.platform

import android.annotation.SuppressLint
import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import io.ktor.client.HttpClient
import io.ktor.client.engine.android.Android
import io.ktor.client.plugins.HttpTimeout
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.security.KeyStore
import java.security.SecureRandom
import java.util.Base64
import java.util.Locale
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** The application context the platform code needs; set once in Application.onCreate. */
@SuppressLint("StaticFieldLeak")
object AndroidPlatform {
    lateinit var context: Context
        private set

    fun init(context: Context) {
        this.context = context.applicationContext
    }
}

/**
 * Values in the app's private preferences, each sealed with an AES key kept
 * in the Android Keystore, so they are unreadable outside this app on this phone.
 */
actual class SecureStore actual constructor() : SecretStore {
    private val prefs = AndroidPlatform.context.getSharedPreferences("commerceos_secure", Context.MODE_PRIVATE)

    actual override suspend fun get(key: String): String? = withContext(Dispatchers.IO) {
        prefs.getString(key, null)?.let(::open)
    }

    actual override suspend fun put(key: String, value: String?) {
        withContext(Dispatchers.IO) {
            prefs.edit().apply { if (value == null) remove(key) else putString(key, seal(value)) }.commit()
        }
    }

    private fun key(): SecretKey {
        val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (keyStore.getEntry(ALIAS, null) as? KeyStore.SecretKeyEntry)?.let { return it.secretKey }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(
                KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build(),
            )
            generateKey()
        }
    }

    private fun seal(plain: String): String {
        val cipher = Cipher.getInstance(AES_GCM).apply { init(Cipher.ENCRYPT_MODE, key()) }
        return Base64.getEncoder().encodeToString(cipher.iv + cipher.doFinal(plain.toByteArray()))
    }

    /** The plain text, or null when it cannot be read, such as after the key was removed. */
    private fun open(sealed: String): String? = runCatching {
        val bytes = Base64.getDecoder().decode(sealed)
        val cipher = Cipher.getInstance(AES_GCM)
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, 12))
        String(cipher.doFinal(bytes, 12, bytes.size - 12))
    }.getOrNull()

    private companion object {
        const val ALIAS = "commerceos-secrets"
        const val AES_GCM = "AES/GCM/NoPadding"
    }
}

actual fun secureRandomBytes(size: Int): ByteArray = ByteArray(size).also { SecureRandom().nextBytes(it) }

actual fun systemLanguage(): String = Locale.getDefault().toLanguageTag()

actual fun deviceName(): String {
    val maker = Build.MANUFACTURER.orEmpty().replaceFirstChar { it.uppercase() }
    val model = Build.MODEL.orEmpty()
    return if (model.startsWith(maker, ignoreCase = true)) model else "$maker $model".trim()
}

actual fun outboxDirectory(): String = File(AndroidPlatform.context.filesDir, "outbox").absolutePath

actual fun httpClient(): HttpClient = HttpClient(Android) {
    install(HttpTimeout) {
        connectTimeoutMillis = 15_000
        requestTimeoutMillis = 120_000
    }
}

actual fun utcOffsetSeconds(epochMillis: Long): Int = java.util.TimeZone.getDefault().getOffset(epochMillis) / 1000
