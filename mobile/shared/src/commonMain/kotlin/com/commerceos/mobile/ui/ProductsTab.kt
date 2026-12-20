package com.commerceos.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.FilledTonalIconButton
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.ProductItem
import com.commerceos.mobile.home.Abilities
import com.commerceos.mobile.products.ProductDetailState
import com.commerceos.mobile.products.ProductsModel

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
    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
        TabTitle(t.tabProducts)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(
                value = state.search,
                onValueChange = model::setSearch,
                placeholder = { Text(t.searchProducts) },
                leadingIcon = { Icon(Icons.Filled.Search, contentDescription = null) },
                singleLine = true,
                modifier = Modifier.weight(1f),
            )
            FilledTonalIconButton(onClick = onScan) { Icon(AppIcons.Barcode, contentDescription = t.scanBarcode) }
        }
        state.notFound?.let { Text(t.notFound(it), color = Brand.Warning, modifier = Modifier.padding(top = 8.dp)) }
        PullToRefreshBox(isRefreshing = state.loading && state.results.isNotEmpty(), onRefresh = model::refresh, modifier = Modifier.fillMaxSize().padding(top = 8.dp)) {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 88.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                state.error?.let { error -> item { ErrorWithRetry(error, model::refresh) } }
                if ((state.loading && state.results.isEmpty()) || state.looking) item { Loading() }
                if (!state.loading && state.error == null && state.results.isEmpty()) {
                    item { Text(t.noProducts, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                }
                items(state.results, key = { it.id }) { product -> ProductRow(product, onClick = { model.open(product.id) }) }
            }
        }
    }
}

@Composable
private fun ProductRow(product: ProductItem, onClick: () -> Unit) {
    val t = LocalTexts.current
    Card(Modifier.clickable(onClick = onClick)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(product.name, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            val currency = product.currencyCode ?: "EUR"
            product.priceMinorUnits?.let { price ->
                Column(horizontalAlignment = Alignment.End) {
                    val sale = product.salePriceMinorUnits
                    if (sale != null) {
                        Text(t.money(sale, currency), fontWeight = FontWeight.SemiBold, color = Brand.Success)
                        Text(t.money(price, currency), style = MaterialTheme.typography.bodySmall, textDecoration = TextDecoration.LineThrough)
                    } else {
                        Text(t.money(price, currency))
                    }
                }
            }
        }
    }
}

private enum class Editing { Price, Stock, Promotion }

@Composable
private fun ProductDetail(model: ProductsModel, state: ProductDetailState, abilities: Abilities, notify: (String) -> Unit) {
    val t = LocalTexts.current
    var editing by remember { mutableStateOf<Editing?>(null) }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        when {
            state.error != null -> ErrorWithRetry(state.error, model::reload)
            state.loading -> Loading()
            else -> {
                Text(state.name, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
                if (state.options.size > 1) {
                    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        state.options.forEach { option ->
                            FilterChip(selected = option.fields.id == state.selected, onClick = { model.select(option.fields.id) }, label = { Text(option.label) })
                        }
                    }
                }
                val sku = state.sku
                if (sku != null) {
                    val f = sku.fields
                    Card {
                        SectionLabel(t.price)
                        Text(f.skuCode, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        if (!f.barcode.isNullOrBlank()) Text(f.barcode, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(t.money(f.price, f.currency), style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold)
                        f.salePrice?.let { sale ->
                            Text(
                                "${t.salePrice}: ${t.money(sale, f.currency)}" + (f.saleEnd?.let { " " + t.saleUntil(it) } ?: ""),
                                color = Brand.Success,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        if (abilities.changePrice) OutlinedButton(onClick = { editing = Editing.Price }) { Text(t.changePrice) }
                    }
                    Card {
                        SectionLabel(t.stock)
                        val stock = state.stock
                        if (stock == null) {
                            Text(t.noStockAccess, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        } else {
                            val unit = t.unit(f.unitType)
                            val names = state.warehouses.associate { it.id to it.name }
                            val many = state.warehouses.size > 1
                            stock.general.forEach { row ->
                                StockLine(t.generalStock + (if (many) " · ${names[row.warehouseId].orEmpty()}" else ""), null, row.quantity, unit)
                            }
                            stock.batches.forEach { batch ->
                                StockLine(
                                    t.lot(batch.lotNumber) + (if (many) " · ${names[batch.warehouseId].orEmpty()}" else ""),
                                    batch.expiryDate?.let(t::expires) ?: t.noExpiry,
                                    batch.quantity,
                                    unit,
                                )
                            }
                            HorizontalDivider(color = MaterialTheme.colorScheme.outline)
                            Row {
                                Text(t.total, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
                                Text("${stock.total}$unit", fontWeight = FontWeight.Bold)
                            }
                            if (abilities.recount || abilities.receive) OutlinedButton(onClick = { editing = Editing.Stock }) { Text(t.changeStock) }
                        }
                    }
                    if (abilities.promote) {
                        OutlinedButton(onClick = { editing = Editing.Promotion }, modifier = Modifier.fillMaxWidth()) { Text(t.createPromotion) }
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
    when (editing) {
        Editing.Price -> PriceDialog(sku.fields, onSave = model::changePrice, onDone = { done(t.changeSaved) }, onDismiss = { editing = null })
        Editing.Stock -> state.stock?.let { stock ->
            StockDialog(sku.fields, stock, state.warehouses, abilities, onSave = model::changeStock, onDone = { done(t.changeSaved) }, onDismiss = { editing = null })
        }
        Editing.Promotion -> PromotionDialog(
            productName = state.name,
            currency = sku.fields.currency,
            onSave = { form -> model.createPromotion(form) { warnings -> notify(warnings.joinToString("\n")) } },
            onDone = { done(t.promotionCreated) },
            onDismiss = { editing = null },
        )
        null -> Unit
    }
}

@Composable
private fun StockLine(label: String, detail: String?, quantity: Long, unit: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(label)
            detail?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
        Text("$quantity$unit", fontWeight = FontWeight.SemiBold)
    }
}
