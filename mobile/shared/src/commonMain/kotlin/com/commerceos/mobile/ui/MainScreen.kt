package com.commerceos.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.AccountCircle
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.app.AppModel
import com.commerceos.mobile.app.Notice
import com.commerceos.mobile.app.Screen
import com.commerceos.mobile.expiring.showExpiringTab
import com.commerceos.mobile.home.AppTab
import com.commerceos.mobile.home.visibleTabs
import kotlinx.coroutines.launch

private fun AppTab.icon(): ImageVector = when (this) {
    AppTab.Home -> Icons.Filled.Home
    AppTab.Orders -> AppIcons.Orders
    AppTab.Products -> AppIcons.Inventory
    AppTab.Expiring -> AppIcons.Hourglass
}

/**
 * The signed-in app, laid out as the MoneyHarpy app: the shop in the top
 * bar with the account menu, tabs at the bottom, and a round + button
 * whose sheet sends documents to Incoming.
 */
@Composable
fun MainScreen(model: AppModel, step: Screen.Home) {
    val t = LocalTexts.current
    val home by model.home.collectAsState()
    val expiringOn by model.expiringTab.collectAsState()
    val expiring by model.expiring.state.collectAsState()
    val orderDetail by model.orders.detail.collectAsState()
    val productDetail by model.products.detail.collectAsState()
    val tabs = visibleTabs(home.abilities, showExpiringTab(expiringOn, expiring.access))
    var chosen by rememberSaveable { mutableStateOf(AppTab.Home) }
    // A tab that went away (switched off, no access) falls back to Home.
    val tab = chosen.takeIf { it in tabs } ?: AppTab.Home
    var adding by rememberSaveable { mutableStateOf(false) }
    var scanningBarcode by rememberSaveable { mutableStateOf(false) }
    var noScanner by remember { mutableStateOf(false) }
    var kind by rememberSaveable { mutableStateOf(IncomingKind.PurchaseInvoice) }
    val snackbar = remember { SnackbarHostState() }
    val scope = rememberCoroutineScope()
    val notify: (String) -> Unit = { text -> scope.launch { snackbar.showSnackbar(text) } }

    // The launchers live here, not in the sheet: the sheet is gone by the time they answer.
    val scan = rememberDocumentScanner(onPages = { model.queue(kind, it) }, onUnavailable = { noScanner = true })
    val pick = rememberFilePicker(onFiles = { files -> files.forEach { model.queue(kind, listOf(it)) } })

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

    if (scanningBarcode) {
        SystemBack(enabled = true) { scanningBarcode = false }
        BarcodeScanner(
            onScanned = { code ->
                scanningBarcode = false
                model.products.scanned(code)
            },
            onCancel = { scanningBarcode = false },
        )
        return
    }

    val detailTitle = when {
        tab == AppTab.Orders && orderDetail != null -> orderDetail?.order?.number ?: ""
        tab == AppTab.Products && productDetail != null -> productDetail?.name ?: ""
        else -> null
    }
    val closeDetail = {
        if (tab == AppTab.Orders) model.orders.close() else model.products.close()
    }
    SystemBack(enabled = detailTitle != null) { closeDetail() }

    Scaffold(
        topBar = {
            TopBar(
                shop = step.device.tenantName.ifBlank { step.server.url.substringAfter("://") },
                user = step.device.userName,
                detailTitle = detailTitle,
                onBack = closeDetail,
                expiringOn = expiringOn,
                onExpiring = model::setExpiringTab,
                onRefresh = {
                    model.reload()
                    when (tab) {
                        AppTab.Home -> Unit
                        AppTab.Orders -> model.orders.refresh()
                        AppTab.Products -> if (productDetail != null) model.products.reload() else model.products.refresh()
                        AppTab.Expiring -> model.expiring.refresh()
                    }
                },
                onSignOut = model::signOut,
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
        bottomBar = {
            NavigationBar(containerColor = MaterialTheme.colorScheme.surfaceContainer) {
                tabs.forEach { item ->
                    NavigationBarItem(
                        selected = tab == item,
                        onClick = { chosen = item },
                        icon = { Icon(item.icon(), contentDescription = null) },
                        label = { Text(tabTitle(item), maxLines = 1) },
                        colors = NavigationBarItemDefaults.colors(
                            indicatorColor = Brand.Navy,
                            selectedIconColor = Color.White,
                            selectedTextColor = MaterialTheme.colorScheme.onSurface,
                            unselectedIconColor = MaterialTheme.colorScheme.onSurfaceVariant,
                            unselectedTextColor = MaterialTheme.colorScheme.onSurfaceVariant,
                        ),
                    )
                }
            }
        },
        floatingActionButton = {
            if (home.canUpload && detailTitle == null) {
                FloatingActionButton(onClick = { adding = true }, shape = RoundedCornerShape(50), containerColor = Brand.Navy, contentColor = Color.White) {
                    Icon(Icons.Filled.Add, contentDescription = t.add)
                }
            }
        },
    ) { padding ->
        Box(Modifier.fillMaxSize().padding(padding)) {
            when (tab) {
                AppTab.Home -> HomeTab(home, onRefresh = model::reload)
                AppTab.Orders -> OrdersTab(model.orders)
                AppTab.Products -> ProductsTab(model.products, home.abilities, onScan = { scanningBarcode = true }, notify = notify)
                AppTab.Expiring -> ExpiringTab(model.expiring, home.abilities.acknowledgeExpiry)
            }
        }
    }

    if (adding) {
        AddSheet(
            kind = kind,
            onKind = { kind = it },
            waiting = home.waiting,
            onDismiss = { adding = false },
            onScan = {
                adding = false
                scan()
            },
            onPick = {
                adding = false
                pick()
            },
        )
    }
    if (noScanner) {
        AlertDialog(
            onDismissRequest = { noScanner = false },
            confirmButton = { TextButton(onClick = { noScanner = false }) { Text(t.close) } },
            text = { Text(t.scannerUnavailable) },
        )
    }
}

@Composable
private fun tabTitle(tab: AppTab): String {
    val t = LocalTexts.current
    return when (tab) {
        AppTab.Home -> t.tabHome
        AppTab.Orders -> t.tabOrders
        AppTab.Products -> t.tabProducts
        AppTab.Expiring -> t.tabExpiring
    }
}

@Composable
private fun TopBar(
    shop: String,
    user: String,
    detailTitle: String?,
    onBack: () -> Unit,
    expiringOn: Boolean,
    onExpiring: (Boolean) -> Unit,
    onRefresh: () -> Unit,
    onSignOut: () -> Unit,
) {
    val t = LocalTexts.current
    var account by remember { mutableStateOf(false) }
    TopAppBar(
        colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
        navigationIcon = {
            if (detailTitle != null) IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = t.back) }
        },
        title = {
            if (detailTitle != null) {
                Text(detailTitle, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
            } else {
                Column {
                    // The shop may have no name set: then the server's host says where this is.
                    Text(shop, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
                    if (user.isNotBlank()) Text(user, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        },
        actions = {
            IconButton(onClick = onRefresh) { Icon(Icons.Filled.Refresh, contentDescription = t.refresh) }
            Box {
                IconButton(onClick = { account = true }) { Icon(Icons.Filled.AccountCircle, contentDescription = t.account) }
                DropdownMenu(expanded = account, onDismissRequest = { account = false }) {
                    DropdownMenuItem(
                        text = { Text(t.expiringTabSwitch) },
                        trailingIcon = { Switch(checked = expiringOn, onCheckedChange = { onExpiring(it) }) },
                        onClick = { onExpiring(!expiringOn) },
                    )
                    HorizontalDivider()
                    DropdownMenuItem(text = { Text(t.signOut) }, onClick = { account = false; onSignOut() })
                }
            }
        },
    )
}

/** The sheet of the + button: send a photo or a file to Incoming, as an invoice or a receipt. */
@Composable
private fun AddSheet(kind: IncomingKind, onKind: (IncomingKind) -> Unit, waiting: Int, onDismiss: () -> Unit, onScan: () -> Unit, onPick: () -> Unit) {
    val t = LocalTexts.current
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = MaterialTheme.colorScheme.surfaceContainer) {
        Column(Modifier.padding(bottom = 24.dp)) {
            Row(
                Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(t.sendAs, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                FilterChip(selected = kind == IncomingKind.PurchaseInvoice, onClick = { onKind(IncomingKind.PurchaseInvoice) }, label = { Text(t.kindInvoice) })
                FilterChip(selected = kind == IncomingKind.Receipt, onClick = { onKind(IncomingKind.Receipt) }, label = { Text(t.kindReceipt) })
            }
            AddItem(AppIcons.Camera, t.takePhoto, t.takePhotoHint, onScan)
            AddItem(AppIcons.Upload, t.uploadFile, t.uploadFileHint, onPick)
            if (waiting > 0) {
                Text(
                    t.waiting(waiting),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
                )
            }
        }
    }
}

@Composable
private fun AddItem(icon: ImageVector, title: String, hint: String, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 20.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Surface(shape = RoundedCornerShape(10.dp), color = MaterialTheme.colorScheme.primaryContainer) {
            Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.onPrimaryContainer, modifier = Modifier.padding(8.dp).size(24.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            Text(hint, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
