package com.commerceos.mobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.app.HomeState
import com.commerceos.mobile.home.AppTab
import com.commerceos.mobile.home.Tone
import com.commerceos.mobile.home.attentionItems
import com.commerceos.mobile.home.attentionTab

/**
 * The Home tab: what to pack, pick and ship today, and what needs
 * attention; a figure or a problem with a tab of its own opens it. Pull
 * down to refresh.
 */
@Composable
fun HomeTab(state: HomeState, tabs: List<AppTab>, onRefresh: () -> Unit, onOpen: (AppTab) -> Unit) {
    val t = LocalTexts.current
    PullToRefreshBox(isRefreshing = state.loading, onRefresh = onRefresh, modifier = Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = ScreenPadding, end = ScreenPadding, bottom = 96.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            TabTitle(t.tabHome)
            if (state.failed) ProblemText(t.refreshFailed)
            Queues(state, openOrders = if (AppTab.Orders in tabs) ({ onOpen(AppTab.Orders) }) else null)
            Attention(state, tabs, onOpen)
            if (state.waiting > 0) Text(t.waiting(state.waiting), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun Queues(state: HomeState, openOrders: (() -> Unit)?) {
    val t = LocalTexts.current
    val today = state.today
    Card {
        SectionLabel(t.pack)
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(today?.toPack?.toString() ?: "–", style = MaterialTheme.typography.displayMedium, fontWeight = FontWeight.Bold)
            Text(
                t.toPack(today?.toPack ?: 0),
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(bottom = 8.dp),
            )
        }
        state.pack?.let { counts ->
            Row(Modifier.height(IntrinsicSize.Min).padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
                Split(t.regular, counts.regular)
                VerticalDivider(Modifier.fillMaxHeight().width(1.dp), color = MaterialTheme.colorScheme.outline)
                Split(t.frozen, counts.frozen)
            }
        }
    }
    Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Card(Modifier.weight(1f).fillMaxHeight(), onClick = openOrders) { Figure(today?.toPick, t.toPick(today?.toPick ?: 0)) }
        Card(Modifier.weight(1f).fillMaxHeight(), onClick = openOrders) { Figure(today?.shipToday, t.toShip(today?.shipToday ?: 0)) }
    }
}

@Composable
private fun Split(label: String, count: Long) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(count.toString(), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
        Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun Figure(count: Long?, label: String) {
    Text(count?.toString() ?: "–", style = MaterialTheme.typography.headlineLarge, fontWeight = FontWeight.Bold)
    Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun Attention(state: HomeState, tabs: List<AppTab>, onOpen: (AppTab) -> Unit) {
    val t = LocalTexts.current
    val today = state.today ?: return
    val items = attentionItems(today)
    SectionHeader(t.needsAttention)
    ListCard {
        if (items.isEmpty()) {
            ListRow(
                t.allClear,
                leading = { IconTile(Icons.Filled.CheckCircle, tint = Brand.Success, background = Brand.SuccessTint) },
                titleWeight = FontWeight.Normal,
            )
        }
        items.forEachIndexed { i, item ->
            if (i > 0) RowDivider(indent = true)
            val danger = item.kind.tone == Tone.Danger
            val tab = attentionTab(item.kind)?.takeIf { it in tabs }
            ListRow(
                t.attention(item.kind, item.count),
                leading = {
                    IconTile(
                        Icons.Filled.Warning,
                        tint = if (danger) MaterialTheme.colorScheme.error else Brand.Warning,
                        background = if (danger) Brand.DangerTint else Brand.WarningTint,
                    )
                },
                titleWeight = FontWeight.Normal,
                onClick = tab?.let { { onOpen(it) } },
            )
        }
    }
}
