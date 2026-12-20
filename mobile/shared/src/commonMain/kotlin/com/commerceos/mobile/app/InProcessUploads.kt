package com.commerceos.mobile.app

import com.commerceos.mobile.outbox.Delivery
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Sends the outbox while the app runs, trying again later (30 s, doubling up
 * to 15 min) when the server cannot be reached. iOS uses it; Android hands
 * the same work to WorkManager, which also runs after the app is closed.
 */
class InProcessUploads(
    private val scope: CoroutineScope,
    private val firstWaitMillis: Long = 30_000,
    private val maxWaitMillis: Long = 15 * 60_000,
    private val deliver: suspend () -> Delivery,
) {
    private var job: Job? = null
    private var sending = false

    /** Sends now; a round already sending finishes first, a wait for the next try is cut short. */
    fun start() {
        val running = job
        if (running != null && running.isActive) {
            if (sending) return
            running.cancel()
        }
        job = scope.launch {
            var wait = firstWaitMillis
            while (true) {
                sending = true
                val result = try {
                    deliver()
                } finally {
                    sending = false
                }
                if (result != Delivery.Retry) break
                delay(wait)
                wait = minOf(wait * 2, maxWaitMillis)
            }
        }
    }
}
