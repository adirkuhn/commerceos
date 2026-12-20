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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.Star
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.commerceos.mobile.api.Batch
import com.commerceos.mobile.api.ProductItem
import com.commerceos.mobile.home.Abilities
import com.commerceos.mobile.products.ProductDetailState
import com.commerceos.mobile.products.ProductsModel
import com.commerceos.mobile.products.rowActions

/** The Products tab: search or scan, then one product's price and stock, and changing them. */
@Composable
fun ProductsTab(model: ProductsModel, abilities: Abilities, onScan: () -> Unit, notify: (String) -> Unit) {
    val detail by model.detail.collectAsState()
    detail?.let {
        ProductDetail(model, it, abilities, notify)
        return
    }
    val t = LocalTexts.current
    val state by model.state.collectAsState()
    LaunchedEffect(model) { model.ensureLoaded() }
    Column(Modifier.fillMaxSize().padding(horizontal = ScreenPadding)) {
        TabTitle(t.tabProducts)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            SearchField(state.search, model::setSearch, t.searchProducts, Modifier.weight(1f))
            FilledTonalIconButton(
                onClick = onScan,
                modifier = Modifier.size(56.dp),
                shape = RoundedCornerShape(28.dp),
                colors = IconButtonDefaults.filledTonalIconButtonColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
            ) { Icon(AppIcons.Barcode, contentDescription = t.scanBarcode) }
        }
        state.notFound?.let { Text(t.notFound(it), color = Brand.Warning, modifier = Modifier.padding(top = 8.dp, start = 4.dp)) }
        // Typing keeps the list and shows a thin bar: the results never blink away.
        Box(Modifier.fillMaxWidth().height(4.dp).padding(horizontal = 8.dp)) {
            if ((state.loading && state.results.isNotEmpty()) || state.looking) LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        PullToRefreshBox(isRefreshing = false, onRefresh = model::refresh, modifier = Modifier.fillMaxSize()) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 4.dp, bottom = 96.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                if (state.loading && state.results.isEmpty()) item { Loading() }
                if (!state.loading && state.error == null && state.results.isEmpty()) {
                    item { EmptyState(AppIcons.Inventory, t.noProducts, t.noProductsHint.takeIf { state.search.isNotBlank() }) }
                }
                itemsIndexed(state.results, key = { _, p -> p.id }) { i, product ->
                    GroupedRow(first = i == 0, last = i == state.results.lastIndex) {
                        ProductRow(product, onClick = { model.open(product.id) })
                    }
                }
            }
        }
    }
}

@Composable
private fun ProductRow(product: ProductItem, onClick: () -> Unit) {
    val t = LocalTexts.current
    val currency = product.currencyCode ?: "EUR"
    ListRow(
        product.name,
        onClick = onClick,
        trailing = {
            product.priceMinorUnits?.let { price ->
                Column(horizontalAlignment = Alignment.End) {
                    val sale = product.salePriceMinorUnits
                    if (sale != null) {
                        Text(t.money(sale, currency), fontWeight = FontWeight.SemiBold, color = Brand.Success)
                        Text(
                            t.money(price, currency),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textDecoration = TextDecoration.LineThrough,
                        )
                    } else {
                        Text(t.money(price, currency), fontWeight = FontWeight.Medium)
                    }
                }
            }
        },
    )
}

/** What is open over the product: a form, or one stock row's sheet. */
private sealed interface Editing {
    data object Price : Editing
    data object Promotion : Editing
    data object NewBatch : Editing
    data class Row(val row: Batch) : Editing
}

@Composable
private fun ProductDetail(model: ProductsModel, state: ProductDetailState, abilities: Abilities, notify: (String) -> Unit) {
    val t = LocalTexts.current
    var editing by remember { mutableStateOf<Editing?>(null) }
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = ScreenPadding, end = ScreenPadding, top = 4.dp, bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        when {
            state.error != null -> ErrorWithRetry(state.error, model::reload)
            state.loading -> Loading()
            else -> {
                if (state.options.size > 1) {
                    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        state.options.forEach { option ->
                            ChoiceChip(option.label, option.fields.id == state.selected) { model.select(option.fields.id) }
                        }
                    }
                }
                val sku = state.sku
                if (sku != null) {
                    val f = sku.fields
                    Card {
                        Row(verticalAlignment = Alignment.Top) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                SectionLabel(t.price)
                                val sale = f.salePrice
                                if (sale != null) {
                                    Text(t.money(sale, f.currency), style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold, color = Brand.Success)
                                    Text(
                                        t.money(f.price, f.currency) + (f.saleEnd?.let { " · " + t.saleUntil(it) } ?: ""),
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                } else {
                                    Text(t.money(f.price, f.currency), style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold)
                                }
                            }
                            if (abilities.changePrice) {
                                IconButton(onClick = { editing = Editing.Price }) { Icon(Icons.Filled.Edit, contentDescription = t.changePrice) }
                            }
                        }
                        val codes = listOfNotNull(f.skuCode.takeIf { it.isNotBlank() }, f.barcode?.takeIf { it.isNotBlank() })
                        if (codes.isNotEmpty()) {
                            Text(codes.joinToString(" · "), style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum", letterSpacing = 0.sp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    StockSection(state, abilities, unit = t.unit(f.unitType), onRow = { editing = Editing.Row(it) }, onNewBatch = { editing = Editing.NewBatch })
                    if (abilities.promote) {
                        ListCard {
                            ListRow(
                                t.createPromotion,
                                leading = { IconTile(Icons.Filled.Star) },
                                onClick = { editing = Editing.Promotion },
                            )
                        }
                    }
                }
            }
        }
    }
    val sku = state.sku ?: return
    val done: (String) -> Unit = { text ->
        editing = null
        notify(text)
    }
    when (val e = editing) {
        Editing.Price -> PriceDialog(sku.fields, onSave = model::changePrice, onDone = { done(t.changeSaved) }, onDismiss = { editing = null })
        Editing.Promotion -> PromotionDialog(
            productName = state.name,
            currency = sku.fields.currency,
            onSave = { form -> model.createPromotion(form) { warnings -> notify(warnings.joinToString("\n")) } },
            onDone = { done(t.promotionCreated) },
            onDismiss = { editing = null },
        )
        Editing.NewBatch -> NewBatchSheet(
            unit = t.unit(sku.fields.unitType),
            warehouses = state.warehouses,
            defaultWarehouse = state.stock?.general?.firstOrNull()?.warehouseId,
            onSave = model::changeStock,
            onDone = { done(t.changeSaved) },
            onDismiss = { editing = null },
        )
        is Editing.Row -> StockRowSheet(
            row = e.row,
            label = stockRowLabel(e.row, state),
            detail = stockRowDetail(e.row, state),
            unit = t.unit(sku.fields.unitType),
            actions = rowActions(e.row, abilities),
            onSave = model::changeStock,
            onDone = { done(t.changeSaved) },
            onDismiss = { editing = null },
        )
        null -> Unit
    }
}

/** A stock row's name: the general stock or the batch's lot. */
@Composable
private fun stockRowLabel(row: Batch, state: ProductDetailState): String {
    val t = LocalTexts.current
    return if (row.general) t.generalStock else t.lot(row.lotNumber)
}

/** What else tells a row apart: its expiry, and its warehouse when the shop has more than one. */
@Composable
private fun stockRowDetail(row: Batch, state: ProductDetailState): String? {
    val t = LocalTexts.current
    val warehouse = state.warehouses.takeIf { it.size > 1 }?.firstOrNull { it.id == row.warehouseId }?.name
    val expiry = if (row.general) null else row.expiryDate?.let(t::expires) ?: t.noExpiry
    return listOfNotNull(expiry, warehouse).joinToString(" · ").ifBlank { null }
}

/**
 * The stock: the general stock of each warehouse, then each batch still
 * good, soonest expiry first, each with what it holds. A row the role may
 * change opens its sheet; New batch books received goods with a lot.
 */
@Composable
private fun StockSection(state: ProductDetailState, abilities: Abilities, unit: String, onRow: (Batch) -> Unit, onNewBatch: () -> Unit) {
    val t = LocalTexts.current
    val stock = state.stock
    SectionHeader(t.stock) {
        if (stock != null) Text(t.totalStock(stock.total, unit), style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
    }
    if (stock == null) {
        Card { Text(t.noStockAccess, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        return
    }
    val rows = stock.general + stock.batches
    ListCard {
        if (rows.isEmpty()) ListRow(t.noStock, titleWeight = FontWeight.Normal)
        rows.forEachIndexed { i, row ->
            if (i > 0) RowDivider(indent = true)
            val actions = rowActions(row, abilities)
            ListRow(
                title = stockRowLabel(row, state),
                subtitle = stockRowDetail(row, state),
                leading = {
                    if (row.general) IconTile(AppIcons.Inventory) else IconTile(AppIcons.Hourglass, tint = Brand.Warning, background = Brand.WarningTint)
                },
                trailing = { Text("${row.quantity}$unit", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold) },
                onClick = if (actions.isNotEmpty()) ({ onRow(row) }) else null,
            )
        }
        if (abilities.receive) {
            RowDivider()
            ListRow(
                t.newBatch,
                leading = { IconTile(Icons.Filled.Add, tint = MaterialTheme.colorScheme.onPrimary, background = MaterialTheme.colorScheme.primary) },
                onClick = onNewBatch,
                titleWeight = FontWeight.SemiBold,
            )
        }
    }
    if (rows.any { rowActions(it, abilities).isNotEmpty() }) {
        Text(t.stockHint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 4.dp))
    }
}
