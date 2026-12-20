package com.commerceos.mobile.settings

import com.commerceos.mobile.platform.SecretStore

/** Choices kept on this phone only, apart from the account: they stay after signing out. */
class LocalSettings(private val store: SecretStore) {
    /** Whether the Expiring tab is shown; on until turned off. */
    suspend fun expiringTab(): Boolean = store.get(EXPIRING_TAB) != "off"

    suspend fun setExpiringTab(on: Boolean) = store.put(EXPIRING_TAB, if (on) null else "off")

    private companion object {
        const val EXPIRING_TAB = "expiring_tab"
    }
}
