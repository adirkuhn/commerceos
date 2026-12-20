package com.commerceos.mobile.outbox

import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.api.SignedOut
import com.commerceos.mobile.api.Upload
import kotlin.coroutines.cancellation.CancellationException

/** Files waiting on the phone to become one incoming document of [kind]. */
class QueuedUpload(val id: String, val kind: IncomingKind, val files: List<Upload>)

/** Where uploads wait until they are sent; it outlives the app being closed. */
interface OutboxStore {
    suspend fun add(kind: IncomingKind, files: List<Upload>)
    /** The waiting uploads, oldest first. */
    suspend fun pending(): List<QueuedUpload>
    suspend fun remove(id: String)
}

/** How a round of sending ended. */
sealed interface Delivery {
    /** Nothing is left: [sent] went to Incoming, [refused] were turned down by the server and dropped. */
    data class Done(val sent: Int, val refused: Int) : Delivery
    /** The server could not be reached or failed; what is left is tried again later. */
    data object Retry : Delivery
    /** The phone was signed out; the uploads wait for the next sign-in. */
    data object SignedOut : Delivery
}

/**
 * Photos and files are saved the moment they are taken or picked and sent
 * when the server can be reached, so a document is never lost to a bad
 * connection.
 */
class Outbox(private val store: OutboxStore) {
    suspend fun add(kind: IncomingKind, files: List<Upload>) {
        if (files.isNotEmpty()) store.add(kind, files)
    }

    suspend fun pendingCount(): Int = store.pending().size

    /** Sends every waiting upload with [upload], oldest first. */
    suspend fun send(upload: suspend (kind: IncomingKind, files: List<Upload>) -> Unit): Delivery {
        var sent = 0
        var refused = 0
        for (item in store.pending()) {
            try {
                upload(item.kind, item.files)
                sent++
            } catch (e: CancellationException) {
                throw e
            } catch (_: SignedOut) {
                return Delivery.SignedOut
            } catch (e: ApiException) {
                if (!isRefusal(e.status)) return Delivery.Retry
                refused++
            } catch (_: Exception) {
                // Offline, a timeout or a broken connection.
                return Delivery.Retry
            }
            store.remove(item.id)
        }
        return Delivery.Done(sent, refused)
    }

    /**
     * A 4xx is the server turning these files down (wrong type, too big, no
     * permission): sending again would not help. 401 (the access token, already
     * refreshed once), 408 and 429 are worth another try, as is every 5xx.
     */
    private fun isRefusal(status: Int) = status in 400..499 && status !in setOf(401, 408, 429)
}
