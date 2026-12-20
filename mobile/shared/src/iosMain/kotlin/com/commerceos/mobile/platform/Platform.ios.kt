package com.commerceos.mobile.platform

import io.ktor.client.HttpClient
import io.ktor.client.engine.darwin.Darwin
import io.ktor.client.plugins.HttpTimeout
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.alloc
import kotlinx.cinterop.convert
import kotlinx.cinterop.memScoped
import kotlinx.cinterop.ptr
import kotlinx.cinterop.usePinned
import kotlinx.cinterop.value
import platform.CoreFoundation.CFDictionaryAddValue
import platform.CoreFoundation.CFDictionaryCreateMutable
import platform.CoreFoundation.CFMutableDictionaryRef
import platform.CoreFoundation.CFRelease
import platform.CoreFoundation.CFTypeRef
import platform.CoreFoundation.CFTypeRefVar
import platform.CoreFoundation.kCFBooleanTrue
import platform.CoreFoundation.kCFTypeDictionaryKeyCallBacks
import platform.CoreFoundation.kCFTypeDictionaryValueCallBacks
import platform.Foundation.CFBridgingRelease
import platform.Foundation.CFBridgingRetain
import platform.Foundation.NSApplicationSupportDirectory
import platform.Foundation.NSData
import platform.Foundation.NSDate
import platform.Foundation.NSTimeZone
import platform.Foundation.dateWithTimeIntervalSince1970
import platform.Foundation.localTimeZone
import platform.Foundation.NSFileManager
import platform.Foundation.NSLocale
import platform.Foundation.NSTemporaryDirectory
import platform.Foundation.NSURL
import platform.Foundation.NSUserDomainMask
import platform.Foundation.create
import platform.Foundation.preferredLanguages
import platform.Security.SecItemAdd
import platform.Security.SecItemCopyMatching
import platform.Security.SecItemDelete
import platform.Security.SecRandomCopyBytes
import platform.Security.errSecSuccess
import platform.Security.kSecAttrAccessible
import platform.Security.kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
import platform.Security.kSecAttrAccount
import platform.Security.kSecAttrService
import platform.Security.kSecClass
import platform.Security.kSecClassGenericPassword
import platform.Security.kSecMatchLimit
import platform.Security.kSecMatchLimitOne
import platform.Security.kSecRandomDefault
import platform.Security.kSecReturnData
import platform.Security.kSecValueData
import platform.UIKit.UIDevice
import platform.posix.memcpy

/**
 * Values as generic-password items in the iOS Keychain, readable after the
 * phone's first unlock (so uploads can go in the background) and never
 * moved to another phone by a backup.
 */
actual class SecureStore actual constructor() : SecretStore {
    actual override suspend fun get(key: String): String? {
        val query = Query(key)
        try {
            query.add(kSecReturnData, kCFBooleanTrue)
            query.add(kSecMatchLimit, kSecMatchLimitOne)
            return memScoped {
                val result = alloc<CFTypeRefVar>()
                if (SecItemCopyMatching(query.dict, result.ptr) != errSecSuccess) return@memScoped null
                (CFBridgingRelease(result.value) as? NSData)?.toByteArray()?.decodeToString()
            }
        } finally {
            query.release()
        }
    }

    actual override suspend fun put(key: String, value: String?) {
        val match = Query(key)
        try {
            SecItemDelete(match.dict)
        } finally {
            match.release()
        }
        if (value == null) return
        val item = Query(key)
        try {
            item.add(kSecValueData, item.retain(value.encodeToByteArray().toNSData()))
            item.add(kSecAttrAccessible, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly)
            SecItemAdd(item.dict, null)
        } finally {
            item.release()
        }
    }

    /** A Keychain query for one key of this app; [release] frees what it holds. */
    private class Query(key: String) {
        private val held = mutableListOf<CFTypeRef?>()
        val dict: CFMutableDictionaryRef? = CFDictionaryCreateMutable(null, 0, kCFTypeDictionaryKeyCallBacks.ptr, kCFTypeDictionaryValueCallBacks.ptr)

        init {
            add(kSecClass, kSecClassGenericPassword)
            add(kSecAttrService, retain(SERVICE))
            add(kSecAttrAccount, retain(key))
        }

        fun retain(value: Any): CFTypeRef? = CFBridgingRetain(value).also { held += it }

        fun add(key: CFTypeRef?, value: CFTypeRef?) {
            CFDictionaryAddValue(dict, key, value)
        }

        fun release() {
            held.forEach { CFRelease(it) }
            held.clear()
            CFRelease(dict)
        }
    }

    private companion object {
        const val SERVICE = "com.commerceos.mobile"
    }
}

internal fun NSData.toByteArray(): ByteArray {
    val size = length.toInt()
    val bytes = ByteArray(size)
    if (size > 0) bytes.usePinned { memcpy(it.addressOf(0), this.bytes, length) }
    return bytes
}

internal fun ByteArray.toNSData(): NSData =
    if (isEmpty()) NSData() else usePinned { NSData.create(bytes = it.addressOf(0), length = size.convert()) }

actual fun secureRandomBytes(size: Int): ByteArray {
    val bytes = ByteArray(size)
    if (size == 0) return bytes
    bytes.usePinned {
        check(SecRandomCopyBytes(kSecRandomDefault, size.convert(), it.addressOf(0)) == errSecSuccess) { "no random bytes" }
    }
    return bytes
}

actual fun systemLanguage(): String = (NSLocale.preferredLanguages.firstOrNull() as? String) ?: "en"

actual fun deviceName(): String = UIDevice.currentDevice.name

actual fun outboxDirectory(): String {
    val base = NSFileManager.defaultManager.URLsForDirectory(NSApplicationSupportDirectory, NSUserDomainMask).firstOrNull() as? NSURL
    return (base?.path ?: NSTemporaryDirectory().trimEnd('/')) + "/outbox"
}

actual fun httpClient(): HttpClient = HttpClient(Darwin) {
    install(HttpTimeout) {
        connectTimeoutMillis = 15_000
        requestTimeoutMillis = 120_000
    }
}

actual fun utcOffsetSeconds(epochMillis: Long): Int =
    NSTimeZone.localTimeZone.secondsFromGMTForDate(NSDate.dateWithTimeIntervalSince1970(epochMillis / 1000.0)).toInt()
