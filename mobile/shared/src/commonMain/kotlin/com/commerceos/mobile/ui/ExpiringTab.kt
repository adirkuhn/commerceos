package com.commerceos.mobile.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.ExpiringBatch
import com.commerceos.mobile.expiring.ExpiringModel

/** The Expiring tab: batches close to expiry, one window at a time, to mark as seen. */
@Composable
fun ExpiringTab(model: ExpiringModel, canAcknowledge: Boolean) {
    val t = LocalTexts.current
    val state by model.state.collectAsState()
    val list = state.list
    Column(Modifier.fillMaxSize().padding(horizontal = ScreenPadding)) {
        TabTitle(t.tabExpiring)
        if (list != null && list.windows.isNotEmpty()) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                list.windows.forEach { w -> ChoiceChip(t.window(w.days, w.openCount), state.window == w.days) { model.selectWindow(w.days) } }
            }
        }
        Box(Modifier.fillMaxWidth().height(4.dp).padding(horizontal = 8.dp)) {
            if (state.loading && list != null) LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        PullToRefreshBox(isRefreshing = false, onRefresh = model::refresh, modifier = Modifier.fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 4.dp, bottom = 96.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                state.actionError?.let { error -> item { ProblemText(error.ifBlank { t.saveFailed }) } }
                if (state.loading && list == null) item { Loading() }
                if (list != null && state.error == null && list.items.isEmpty()) {
                    item { EmptyState(Icons.Filled.CheckCircle, t.nothingExpires) }
                }
                val items = list?.items.orEmpty()
                itemsIndexed(items, key = { _, b -> b.batchId }) { i, batch ->
                    GroupedRow(first = i == 0, last = i == items.lastIndex) {
                        ExpiringRow(batch, canAcknowledge, onSeen = { model.acknowledge(batch.batchId) })
                    }
                }
            }
        }
    }
}

@Composable
private fun ExpiringRow(batch: ExpiringBatch, canAcknowledge: Boolean, onSeen: () -> Unit) {
    val t = LocalTexts.current
    val soon = batch.daysLeft <= 7
    Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 12.dp, bottom = if (canAcknowledge) 4.dp else 12.dp)) {
        Row(Modifier.padding(end = 8.dp), verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(batch.productName, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
                Text(
                    listOf(t.lot(batch.lotNumber), t.expires(batch.expiryDate.take(10)), batch.warehouseName).filter { it.isNotBlank() }.joinToString(" · "),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    "${batch.quantity}${if (batch.weightPool) "g" else ""} · ${batch.skuCode}",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Tag(
                t.daysLeft(batch.daysLeft),
                color = if (soon) MaterialTheme.colorScheme.error else Brand.Warning,
                background = if (soon) Brand.DangerTint else Brand.WarningTint,
            )
        }
        if (canAcknowledge) {
            TextButton(onClick = onSeen, modifier = Modifier.align(Alignment.End)) { Text(t.markSeen) }
        }
    }
}
