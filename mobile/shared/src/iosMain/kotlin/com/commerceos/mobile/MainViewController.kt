package com.commerceos.mobile

import androidx.compose.ui.window.ComposeUIViewController
import com.commerceos.mobile.app.AppModel
import com.commerceos.mobile.app.InProcessUploads
import com.commerceos.mobile.app.createAppModel
import com.commerceos.mobile.ui.App
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import platform.UIKit.UIViewController

/** The iOS app's one model; the SwiftUI host reaches it as IosApp.shared. */
object IosApp {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    val model: AppModel by lazy {
        val model = createAppModel(scope)
        val uploads = InProcessUploads(scope) { model.deliver() }
        model.scheduleUpload = uploads::start
        model
    }

    /** A commerceos:// link the system opened the app with (a scanned connect QR code). */
    fun open(url: String) = model.open(url)

    /** The app came to the front: send what waits. */
    fun resume() = model.scheduleUpload()
}

/** The Compose UI for the SwiftUI host. */
fun MainViewController(): UIViewController = ComposeUIViewController { App(IosApp.model) }
