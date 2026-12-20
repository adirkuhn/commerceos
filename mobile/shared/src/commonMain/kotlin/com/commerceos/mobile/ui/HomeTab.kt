package com.commerceos.mobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.app.HomeState
import com.commerceos.mobile.home.Tone
import com.commerceos.mobile.home.attentionItems

/** The Home tab: what to pack, pick and ship today, and what needs attention. Pull down to refresh. */
@Composable
fun HomeTab(state: HomeState, onRefresh: () -> Unit) {
    val t = LocalTexts.current
    PullToRefreshBox(isRefreshing = state.loading, onRefresh = onRefresh, modifier = Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            TabTitle(t.tabHome)
            if (state.failed) ProblemText(t.refreshFailed)
            Queues(state)
            Attention(state)
            if (state.waiting > 0) Text(t.waiting(state.waiting), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun Queues(state: HomeState) {
    val t = LocalTexts.current
    val today = state.today
    Card {
        Text(t.pack.uppercase(), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(today?.toPack?.toString() ?: "–", style = MaterialTheme.typography.displaySmall, fontWeight = FontWeight.Bold)
            Text(t.toPack(today?.toPack ?: 0), style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(bottom = 6.dp))
        }
        state.pack?.let { counts ->
            Row(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                Split(t.regular, counts.regular)
                Split(t.frozen, counts.frozen)
            }
        }
    }
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Card(Modifier.weight(1f)) { Figure(today?.toPick, t.toPick(today?.toPick ?: 0)) }
        Card(Modifier.weight(1f)) { Figure(today?.shipToday, t.toShip(today?.shipToday ?: 0)) }
    }
}

@Composable
private fun Split(label: String, count: Long) {
    Column {
        Text(count.toString(), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
        Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun Figure(count: Long?, label: String) {
    Text(count?.toString() ?: "–", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold)
    Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun Attention(state: HomeState) {
    val t = LocalTexts.current
    val today = state.today ?: return
    val items = attentionItems(today)
    Card {
        Text(t.needsAttention.uppercase(), style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
        if (items.isEmpty()) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Filled.CheckCircle, contentDescription = null, tint = Brand.Success, modifier = Modifier.size(18.dp))
                Text(t.allClear, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        items.forEach { item ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(
                    Icons.Filled.Warning,
                    contentDescription = null,
                    tint = if (item.kind.tone == Tone.Danger) MaterialTheme.colorScheme.error else Brand.Warning,
                    modifier = Modifier.size(18.dp),
                )
                Text(t.attention(item.kind, item.count))
            }
        }
    }
}
