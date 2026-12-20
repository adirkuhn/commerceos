package com.commerceos.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.QueueEntry
import com.commerceos.mobile.orders.OrderDetailState
import com.commerceos.mobile.orders.OrdersModel
import com.commerceos.mobile.orders.QueueView
import com.commerceos.mobile.orders.customerName
import com.commerceos.mobile.orders.orderNumber

/** The Orders tab: the orders to pick, regular or frozen, searched; tap one to see what to pick. */
@Composable
fun OrdersTab(model: OrdersModel) {
    val detail by model.detail.collectAsState()
    detail?.let {
        OrderDetail(it, onRetry = { model.open(it.id) })
        return
    }
    val t = LocalTexts.current
    val state by model.state.collectAsState()
    LaunchedEffect(model) { model.ensureLoaded() }
    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
        TabTitle(t.tabOrders)
        OutlinedTextField(
            value = state.query.search,
            onValueChange = model::setSearch,
            placeholder = { Text(t.searchOrders) },
            leadingIcon = { Icon(Icons.Filled.Search, contentDescription = null) },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            QueueView.entries.forEach { view ->
                val count = when (view) {
                    QueueView.All -> null
                    QueueView.Regular -> state.counts?.regular
                    QueueView.Frozen -> state.counts?.frozen
                }
                val label = when (view) {
                    QueueView.All -> t.all
                    QueueView.Regular -> t.regular
                    QueueView.Frozen -> t.frozen
                }
                FilterChip(
                    selected = state.query.view == view,
                    onClick = { model.setView(view) },
                    label = { Text(if (count != null) "$label ($count)" else label) },
                )
            }
        }
        PullToRefreshBox(isRefreshing = state.loading && state.entries.isNotEmpty(), onRefresh = model::refresh, modifier = Modifier.fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 88.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                if (state.loading && state.entries.isEmpty()) item { Loading() }
                if (!state.loading && state.error == null && state.entries.isEmpty()) {
                    item { Text(t.noOrders, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
                if (state.entries.isNotEmpty()) {
                    item { Text(t.orderCount(state.total), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
                items(state.entries, key = { it.order.id }) { entry -> OrderRow(entry, onClick = { model.open(entry.order.id) }) }
                if (state.entries.isNotEmpty() && state.entries.size < state.total) {
                    item { OutlinedButton(onClick = model::loadMore, enabled = !state.loading, modifier = Modifier.fillMaxWidth()) { Text(t.loadMore) } }
                }
            }
        }
    }
}

@Composable
private fun OrderRow(entry: QueueEntry, onClick: () -> Unit) {
    val t = LocalTexts.current
    val order = entry.order
    Card(Modifier.clickable(onClick = onClick)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(orderNumber(order), fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            val busy = when {
                entry.lock?.activity == "picking" -> t.beingPicked
                entry.lock?.activity == "packing" || entry.inPacking -> t.beingPacked
                else -> null
            }
            busy?.let { Text(it, style = MaterialTheme.typography.labelMedium, color = Brand.Warning) }
        }
        customerName(order).takeIf { it.isNotBlank() }?.let { Text(it) }
        val delivery = order.localDelivery?.takeIf { it.date.isNotBlank() }
        val shipBy = order.shipByDate
        val whenText = when {
            delivery != null -> t.delivery(delivery.date, listOf(delivery.slotStart, delivery.slotEnd).filter { it.isNotBlank() }.joinToString("–").ifBlank { null })
            shipBy != null -> t.shipBy(shipBy)
            else -> null
        }
        whenText?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
}

@Composable
private fun OrderDetail(state: OrderDetailState, onRetry: () -> Unit) {
    val t = LocalTexts.current
    val order = state.order
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        when {
            state.error != null -> ErrorWithRetry(state.error, onRetry)
            order == null -> Loading()
            else -> {
                Card {
                    SectionLabel(t.customer)
                    Text(order.customer.ifBlank { "–" }, style = MaterialTheme.typography.titleMedium)
                    order.deliveryDay?.let { Text(t.delivery(it, order.deliverySlot)) }
                    order.shipBy?.let { Text(t.shipBy(it)) }
                    if (order.shippingMethod.isNotBlank()) Text(order.shippingMethod, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (order.note.isNotBlank()) {
                    Card {
                        SectionLabel(t.note)
                        Text(order.note)
                    }
                }
                Card {
                    SectionLabel(t.items)
                    order.lines.forEachIndexed { i, line ->
                        if (i > 0) HorizontalDivider(color = MaterialTheme.colorScheme.outline)
                        Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Text("${line.quantity}×", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                            Column(Modifier.weight(1f)) {
                                Text(line.name)
                                if (line.skuCode.isNotBlank()) {
                                    Text(line.skuCode, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                if (!line.linked) Text(t.notLinked, style = MaterialTheme.typography.bodySmall, color = Brand.Warning)
                                if (line.stockPending) {
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                        Icon(Icons.Filled.Warning, contentDescription = null, tint = Brand.Warning, modifier = Modifier.size(16.dp))
                                        Text(t.stockPending, style = MaterialTheme.typography.bodySmall, color = Brand.Warning)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun Loading() {
    Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
}
