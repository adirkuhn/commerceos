package com.commerceos.mobile.app

import com.commerceos.mobile.auth.Credentials
import com.commerceos.mobile.outbox.FileOutboxStore
import com.commerceos.mobile.outbox.Outbox
import com.commerceos.mobile.platform.SecureStore
import com.commerceos.mobile.settings.LocalSettings
import com.commerceos.mobile.platform.deviceName
import com.commerceos.mobile.platform.httpClient
import com.commerceos.mobile.platform.outboxDirectory
import kotlinx.coroutines.CoroutineScope
import kotlinx.io.files.Path

/** The app as the platforms run it: the phone's secret store, network and outbox folder. */
fun createAppModel(scope: CoroutineScope): AppModel {
    val store = SecureStore()
    return AppModel(
        credentials = Credentials(store),
        http = httpClient(),
        outbox = Outbox(FileOutboxStore(Path(outboxDirectory()))),
        scope = scope,
        deviceName = deviceName(),
        settings = LocalSettings(store),
    )
}
