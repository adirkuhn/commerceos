package com.commerceos.mobile.expiring

import com.commerceos.mobile.api.ApiRequest
import com.commerceos.mobile.api.CloseToExpiry
import com.commerceos.mobile.api.segment
import com.commerceos.mobile.app.Session
import com.commerceos.mobile.app.errorText
import com.commerceos.mobile.app.isRefused
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Whether the shop has the close-to-expiry list for this user. The admin
 * has no switch for batch expiry, so the answer of the list itself
 * decides: a 403 or 404 means no access or no such feature. A server
 * that can't be reached says nothing about it.
 */
enum class ExpiryAccess { Unknown, Available, Refused }

/**
 * Whether to show the Expiring tab: the phone's own switch (on by
 * default) and the shop's answer. Until the answer is in, the tab waits,
 * so it does not show and then vanish.
 */
fun showExpiringTab(switchOn: Boolean, access: ExpiryAccess): Boolean = switchOn && access == ExpiryAccess.Available

/** What a load of the list says about access: refused only on 403/404, never on an outage. */
fun expiryAccessOf(failure: Throwable?): ExpiryAccess = if (failure != null && isRefused(failure)) ExpiryAccess.Refused else ExpiryAccess.Available

/** Marks a batch as seen for the window it is in now. */
fun acknowledgeRequest(batchId: String, windowDays: Int): ApiRequest =
    ApiRequest("POST", "/inventory/batches/${segment(batchId)}/expiry-acknowledgements", buildJsonObject { put("window_days", windowDays) })

data class ExpiringState(
    val access: ExpiryAccess = ExpiryAccess.Unknown,
    val window: Int? = null,
    val list: CloseToExpiry? = null,
    val loading: Boolean = false,
    val error: String? = null,
    /** The error of the last "mark as seen". */
    val actionError: String? = null,
)

/** The Expiring tab: one close-to-expiry window's batches, and marking them as seen. */
class ExpiringModel(private val session: Session, private val scope: CoroutineScope) {
    private val _state = MutableStateFlow(ExpiringState())
    val state: StateFlow<ExpiringState> = _state.asStateFlow()
    private var loading: Job? = null

    fun refresh() = load(_state.value.window)

    fun selectWindow(days: Int) = load(days)

    private fun load(window: Int?) {
        loading?.cancel()
        _state.update { it.copy(window = window, loading = true, error = null) }
        loading = scope.launch {
            try {
                val list = session.call { it.closeToExpiry(window) }
                _state.update { it.copy(access = ExpiryAccess.Available, list = list, window = list.window?.days ?: window, loading = false) }
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                _state.update { it.copy(access = expiryAccessOf(e), loading = false, error = errorText(e)) }
            }
        }
    }

    fun acknowledge(batchId: String) {
        val window = _state.value.list?.window?.days ?: _state.value.window ?: return
        scope.launch {
            try {
                session.call { it.send(acknowledgeRequest(batchId, window)) }
                _state.update { s -> s.copy(actionError = null, list = s.list?.let { l -> l.copy(items = l.items.filter { it.batchId != batchId }) }) }
                load(window)
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                _state.update { it.copy(actionError = errorText(e)) }
            }
        }
    }

    fun forget() {
        loading?.cancel()
        _state.value = ExpiringState()
    }
}
