package com.commerceos.mobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.commerceos.mobile.api.LineBatch
import com.commerceos.mobile.api.QueueEntry
import com.commerceos.mobile.orders.LineView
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
    Column(Modifier.fillMaxSize().padding(horizontal = ScreenPadding)) {
        TabTitle(t.tabOrders)
        SearchField(state.query.search, model::setSearch, t.searchOrders)
        Row(Modifier.horizontalScroll(rememberScrollState()).padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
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
                ChoiceChip(if (count != null) "$label · $count" else label, state.query.view == view) { model.setView(view) }
            }
        }
        Box(Modifier.fillMaxWidth().padding(top = 6.dp).height(4.dp).padding(horizontal = 8.dp)) {
            if (state.loading && state.entries.isNotEmpty()) LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        PullToRefreshBox(isRefreshing = false, onRefresh = model::refresh, modifier = Modifier.fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 4.dp, bottom = 96.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                if (state.loading && state.entries.isEmpty()) item { Loading() }
                if (!state.loading && state.error == null && state.entries.isEmpty()) {
                    item { EmptyState(AppIcons.Orders, t.noOrders, t.noOrdersHint.takeIf { state.query.search.isBlank() }) }
                }
                if (state.entries.isNotEmpty()) {
                    item {
                        Text(
                            t.orderCount(state.total),
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(start = 4.dp, bottom = 6.dp, top = 4.dp),
                        )
                    }
                }
                itemsIndexed(state.entries, key = { _, e -> e.order.id }) { i, entry ->
                    GroupedRow(first = i == 0, last = i == state.entries.lastIndex) {
                        OrderRow(entry, onClick = { model.open(entry.order.id) })
                    }
                }
                if (state.entries.isNotEmpty() && state.entries.size < state.total) {
                    item {
                        OutlinedButton(onClick = model::loadMore, enabled = !state.loading, modifier = Modifier.fillMaxWidth().padding(top = 12.dp)) { Text(t.loadMore) }
                    }
                }
            }
        }
    }
}

/**
 * A row of a long list drawn as one card: the first and last round their
 * corners, a hairline between rows. Each row is its own lazy item.
 */
@Composable
fun GroupedRow(first: Boolean, last: Boolean, content: @Composable () -> Unit) {
    val r = 16.dp
    val shape = RoundedCornerShape(topStart = if (first) r else 0.dp, topEnd = if (first) r else 0.dp, bottomStart = if (last) r else 0.dp, bottomEnd = if (last) r else 0.dp)
    androidx.compose.material3.Surface(shape = shape, color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
        Column {
            if (!first) RowDivider()
            content()
        }
    }
}

@Composable
private fun OrderRow(entry: QueueEntry, onClick: () -> Unit) {
    val t = LocalTexts.current
    val order = entry.order
    val delivery = order.localDelivery?.takeIf { it.date.isNotBlank() }
    val shipBy = order.shipByDate
    val whenText = when {
        delivery != null -> t.delivery(delivery.date, listOf(delivery.slotStart, delivery.slotEnd).filter { it.isNotBlank() }.joinToString("–").ifBlank { null })
        shipBy != null -> t.shipBy(shipBy)
        else -> null
    }
    val busy = when {
        entry.lock?.activity == "picking" -> t.beingPicked
        entry.lock?.activity == "packing" || entry.inPacking -> t.beingPacked
        else -> null
    }
    ListRow(
        title = customerName(order).ifBlank { orderNumber(order) },
        subtitle = listOfNotNull(orderNumber(order).takeIf { customerName(order).isNotBlank() }, whenText).joinToString(" · ").ifBlank { null },
        onClick = onClick,
        below = busy?.let { { Box(Modifier.padding(top = 4.dp)) { Tag(it, Brand.Warning, Brand.WarningTint) } } },
    )
}

@Composable
private fun OrderDetail(state: OrderDetailState, onRetry: () -> Unit) {
    val t = LocalTexts.current
    val order = state.order
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = ScreenPadding, end = ScreenPadding, top = 4.dp, bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        when {
            state.error != null -> ErrorWithRetry(state.error, onRetry)
            order == null -> Loading()
            else -> {
                Card {
                    Text(order.customer.ifBlank { "–" }, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                    val facts = listOfNotNull(
                        order.deliveryDay?.let { t.delivery(it, order.deliverySlot) },
                        order.shipBy?.let { t.shipBy(it) },
                        order.shippingMethod.takeIf { it.isNotBlank() },
                    )
                    facts.forEach { Text(it, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
                if (order.note.isNotBlank()) {
                    Card {
                        SectionLabel(t.note)
                        Text(order.note)
                    }
                }
                SectionHeader(t.items) {
                    Text(
                        t.itemCount(order.lines.sumOf { it.quantity }),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                ListCard {
                    order.lines.forEachIndexed { i, line ->
                        if (i > 0) RowDivider(indent = true)
                        LineRow(line)
                    }
                }
            }
        }
    }
}

@Composable
private fun LineRow(line: LineView) {
    val t = LocalTexts.current
    Row(Modifier.fillMaxWidth().padding(16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
        // The quantity in a tile, so a picker reads it first.
        Box(
            Modifier.defaultMinSize(minWidth = 40.dp, minHeight = 40.dp).background(MaterialTheme.colorScheme.primaryContainer, RoundedCornerShape(10.dp)).padding(horizontal = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text("${line.quantity}×", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onPrimaryContainer, textAlign = TextAlign.Center)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(line.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
            if (line.skuCode.isNotBlank()) {
                Text(line.skuCode, style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum", letterSpacing = 0.sp), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            line.batches.forEach { BatchTaken(it, showQuantity = line.batches.size > 1) }
            if (!line.linked) Text(t.notLinked, style = MaterialTheme.typography.bodySmall, color = Brand.Warning)
            if (line.stockPending) {
                Row(Modifier.padding(top = 2.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Icon(Icons.Filled.Warning, contentDescription = null, tint = Brand.Warning, modifier = Modifier.size(16.dp))
                    Text(t.stockPending, style = MaterialTheme.typography.bodySmall, color = Brand.Warning)
                }
            }
        }
    }
}

/** One batch a line was taken from: its lot and expiry, and how many when the line is split. */
@Composable
private fun BatchTaken(batch: LineBatch, showQuantity: Boolean) {
    val t = LocalTexts.current
    Row(
        Modifier.padding(top = 4.dp).background(MaterialTheme.colorScheme.background, RoundedCornerShape(8.dp)).padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(AppIcons.Hourglass, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(14.dp))
        Text(
            listOfNotNull(t.lot(batch.lotNumber), batch.expiryDate?.let(t::expires) ?: t.noExpiry).joinToString(" · "),
            style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (showQuantity) Text("${batch.quantity}×", style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Bold, color = Color.Unspecified)
    }
}
