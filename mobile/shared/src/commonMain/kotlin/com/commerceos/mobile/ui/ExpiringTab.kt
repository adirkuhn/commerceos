package com.commerceos.mobile.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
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
    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
        TabTitle(t.tabExpiring)
        if (list != null && list.windows.isNotEmpty()) {
            Row(Modifier.horizontalScroll(rememberScrollState()).padding(bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                list.windows.forEach { w ->
                    FilterChip(selected = state.window == w.days, onClick = { model.selectWindow(w.days) }, label = { Text(t.window(w.days, w.openCount)) })
                }
            }
        }
        PullToRefreshBox(isRefreshing = state.loading && list != null, onRefresh = model::refresh, modifier = Modifier.fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 88.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                state.actionError?.let { error -> item { ProblemText(error.ifBlank { t.saveFailed }) } }
                if (state.loading && list == null) item { Loading() }
                if (list != null && state.error == null && list.items.isEmpty()) {
                    item { Text(t.nothingExpires, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
                items(list?.items.orEmpty(), key = { it.batchId }) { batch ->
                    ExpiringRow(batch, canAcknowledge, onSeen = { model.acknowledge(batch.batchId) })
                }
            }
        }
    }
}

@Composable
private fun ExpiringRow(batch: ExpiringBatch, canAcknowledge: Boolean, onSeen: () -> Unit) {
    val t = LocalTexts.current
    Card {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(batch.productName, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            Text(
                t.daysLeft(batch.daysLeft),
                style = MaterialTheme.typography.labelLarge,
                color = if (batch.daysLeft <= 7) MaterialTheme.colorScheme.error else Brand.Warning,
            )
        }
        Text(
            listOf(t.lot(batch.lotNumber), t.expires(batch.expiryDate), batch.warehouseName).filter { it.isNotBlank() }.joinToString(" · "),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("${batch.quantity}${if (batch.weightPool) "g" else ""} · ${batch.skuCode}", modifier = Modifier.weight(1f))
            if (canAcknowledge) OutlinedButton(onClick = onSeen) { Text(t.markSeen) }
        }
    }
}
