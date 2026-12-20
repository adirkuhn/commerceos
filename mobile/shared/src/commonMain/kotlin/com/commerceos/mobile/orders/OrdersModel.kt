package com.commerceos.mobile.orders

import com.commerceos.mobile.api.QueueCounts
import com.commerceos.mobile.api.QueueEntry
import com.commerceos.mobile.app.Session
import com.commerceos.mobile.app.errorText
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** The Orders tab: the picking queue, filtered and searched, and one order opened. */
data class OrdersState(
    val query: QueueQuery = QueueQuery(),
    val entries: List<QueueEntry> = emptyList(),
    val total: Long = 0,
    val counts: QueueCounts? = null,
    val loading: Boolean = false,
    /** The server's error text, or "" when the server could not be reached. */
    val error: String? = null,
)

/** An opened order: loading, its view, or what went wrong. */
data class OrderDetailState(val id: String, val order: OrderView? = null, val loading: Boolean = true, val error: String? = null)

class OrdersModel(private val session: Session, private val scope: CoroutineScope) {
    private val _state = MutableStateFlow(OrdersState())
    val state: StateFlow<OrdersState> = _state.asStateFlow()

    private val _detail = MutableStateFlow<OrderDetailState?>(null)
    val detail: StateFlow<OrderDetailState?> = _detail.asStateFlow()

    private var loading: Job? = null
    private var loaded = false

    /** Loads the queue the first time the tab is shown. */
    fun ensureLoaded() {
        if (!loaded) refresh()
    }

    fun setView(view: QueueView) {
        if (view == _state.value.query.view) return
        load(_state.value.query.copy(view = view, page = 1))
    }

    /** A search typed in: asked once typing pauses. */
    fun setSearch(text: String) {
        val query = _state.value.query.copy(search = text, page = 1)
        _state.update { it.copy(query = query) }
        load(query, pause = SEARCH_PAUSE_MS)
    }

    fun refresh() = load(_state.value.query.copy(page = 1))

    /** The next page, when there is one. */
    fun loadMore() {
        val s = _state.value
        if (s.loading || s.entries.size >= s.total) return
        load(s.query.copy(page = s.query.page + 1), append = true)
    }

    private fun load(query: QueueQuery, append: Boolean = false, pause: Long = 0) {
        loading?.cancel()
        _state.update { it.copy(query = query, loading = true, error = null) }
        loaded = true
        loading = scope.launch {
            if (pause > 0) delay(pause)
            try {
                val page = session.call { it.pickingQueue(query.path()) }
                _state.update {
                    it.copy(
                        entries = if (append) it.entries + page.entries else page.entries,
                        total = page.total,
                        counts = page.counts ?: it.counts.takeIf { query.view == QueueView.All },
                        loading = false,
                    )
                }
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) throw e
                _state.update { it.copy(loading = false, error = errorText(e)) }
            }
        }
    }

    fun open(id: String) {
        _detail.value = OrderDetailState(id)
        scope.launch {
            try {
                val order = orderViewOf(session.call { it.salesOrder(id) })
                if (_detail.value?.id == id) _detail.value = OrderDetailState(id, order, loading = false)
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) throw e
                if (_detail.value?.id == id) _detail.value = OrderDetailState(id, loading = false, error = errorText(e))
            }
        }
    }

    fun close() {
        _detail.value = null
    }

    /** Forgets the shop's orders (signing out). */
    fun reset() {
        loading?.cancel()
        loaded = false
        _state.value = OrdersState()
        _detail.value = null
    }

    private companion object {
        const val SEARCH_PAUSE_MS = 350L
    }
}
