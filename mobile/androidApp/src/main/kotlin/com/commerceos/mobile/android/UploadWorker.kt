package com.commerceos.mobile.android

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.commerceos.mobile.outbox.Delivery
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.concurrent.TimeUnit

/**
 * Sends the documents waiting in the outbox to Incoming in the background:
 * when the phone is online, also after the app was closed, trying again
 * later when the server cannot be reached.
 */
class UploadWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val model = (applicationContext as CommerceOSApplication).model
        return when (withContext(Dispatchers.Main) { model.deliver() }) {
            is Delivery.Done -> Result.success()
            Delivery.Retry -> Result.retry()
            // They wait for the next sign-in, which starts sending again.
            Delivery.SignedOut -> Result.success()
        }
    }

    companion object {
        /** Sends what is waiting once the phone is online; something added meanwhile goes in the same round. */
        fun start(context: Context) {
            val request = OneTimeWorkRequestBuilder<UploadWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork("send-incoming", ExistingWorkPolicy.APPEND_OR_REPLACE, request)
        }
    }
}
