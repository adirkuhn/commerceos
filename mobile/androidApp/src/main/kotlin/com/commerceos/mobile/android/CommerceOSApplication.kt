package com.commerceos.mobile.android

import android.app.Application
import com.commerceos.mobile.app.AppModel
import com.commerceos.mobile.app.createAppModel
import com.commerceos.mobile.platform.AndroidPlatform
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob

/** Holds the app's one model, so it outlives screen rotations and serves the upload worker. */
class CommerceOSApplication : Application() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    val model: AppModel by lazy {
        createAppModel(scope).also { it.scheduleUpload = { UploadWorker.start(this) } }
    }

    override fun onCreate() {
        super.onCreate()
        AndroidPlatform.init(this)
    }
}
