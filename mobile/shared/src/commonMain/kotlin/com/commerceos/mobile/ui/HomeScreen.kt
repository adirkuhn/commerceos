package com.commerceos.mobile.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.app.AppModel
import com.commerceos.mobile.app.HomeState
import com.commerceos.mobile.app.Notice
import com.commerceos.mobile.app.Screen
import com.commerceos.mobile.home.Tone
import com.commerceos.mobile.home.attentionItems

/** The shop's day: what to pack and pick, what needs attention, and sending documents to Incoming. */
@Composable
fun HomeScreen(model: AppModel, step: Screen.Home) {
    val t = LocalTexts.current
    val state by model.home.collectAsState()
    val snackbar = remember { SnackbarHostState() }
    var menu by remember { mutableStateOf(false) }
    LaunchedEffect(model) {
        model.notices.collect { notice ->
            snackbar.showSnackbar(
                when (notice) {
                    Notice.Saved -> t.saved
                    is Notice.Refused -> t.refused(notice.count)
                },
            )
        }
    }
    Scaffold(
        snackbarHost = { SnackbarHost(snackbar) },
        topBar = {
            TopAppBar(
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
                title = {
                    Column {
                        // The shop may have no name set: then the server's host says where this is.
                        Text(step.device.tenantName.ifBlank { step.server.url.substringAfter("://") }, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
                        if (step.device.userName.isNotBlank()) {
                            Text(step.device.userName, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                },
                actions = {
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, contentDescription = t.signOut) }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text(t.refresh) }, onClick = { menu = false; model.reload() })
                            DropdownMenuItem(text = { Text(t.signOut) }, onClick = { menu = false; model.signOut() })
                        }
                    }
                },
            )
        },
    ) { padding ->
        PullToRefreshBox(
            isRefreshing = state.loading,
            onRefresh = { model.reload() },
            modifier = Modifier.fillMaxSize().padding(padding),
        ) {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (state.failed) ProblemText(t.refreshFailed)
                Queues(state)
                Attention(state)
                if (state.canUpload) Incoming(model, state)
            }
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

@Composable
private fun Incoming(model: AppModel, state: HomeState) {
    val t = LocalTexts.current
    var kind by rememberSaveable { mutableStateOf(IncomingKind.PurchaseInvoice) }
    var noScanner by remember { mutableStateOf(false) }
    val scan = rememberDocumentScanner(onPages = { model.queue(kind, it) }, onUnavailable = { noScanner = true })
    val pick = rememberFilePicker(onFiles = { files -> files.forEach { model.queue(kind, listOf(it)) } })
    Card {
        Text(t.incoming.uppercase(), style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
        Text(t.incomingIntro, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(selected = kind == IncomingKind.PurchaseInvoice, onClick = { kind = IncomingKind.PurchaseInvoice }, label = { Text(t.kindInvoice) })
            FilterChip(selected = kind == IncomingKind.Receipt, onClick = { kind = IncomingKind.Receipt }, label = { Text(t.kindReceipt) })
        }
        Button(onClick = scan, modifier = Modifier.fillMaxWidth()) { Text(t.takePhoto) }
        OutlinedButton(onClick = pick, modifier = Modifier.fillMaxWidth()) { Text(t.uploadFile) }
        if (state.waiting > 0) Text(t.waiting(state.waiting), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (noScanner) {
        AlertDialog(
            onDismissRequest = { noScanner = false },
            confirmButton = { TextButton(onClick = { noScanner = false }) { Text(t.close) } },
            text = { Text(t.scannerUnavailable) },
        )
    }
}
