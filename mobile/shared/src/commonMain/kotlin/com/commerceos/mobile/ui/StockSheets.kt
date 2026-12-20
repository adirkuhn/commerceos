package com.commerceos.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Add
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.Batch
import com.commerceos.mobile.api.Warehouse
import com.commerceos.mobile.products.RemoveReason
import com.commerceos.mobile.products.RowAction
import com.commerceos.mobile.products.StockAction
import com.commerceos.mobile.products.parseCount
import com.commerceos.mobile.products.quantityAfter
import com.commerceos.mobile.products.stockActionFor
import com.commerceos.mobile.products.stockProblem
import com.commerceos.mobile.time.isDate
import kotlinx.coroutines.launch

/**
 * One stock row's sheet: what it holds, then Add, Remove or Recount, then
 * how many. The sheet shows what the row will hold and the button says
 * what it books, so that one tap is the confirmation.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StockRowSheet(
    row: Batch,
    label: String,
    detail: String?,
    unit: String,
    actions: List<RowAction>,
    onSave: suspend (StockAction) -> String?,
    onDone: () -> Unit,
    onDismiss: () -> Unit,
) {
    val t = LocalTexts.current
    var action by remember { mutableStateOf(actions.singleOrNull()) }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        SheetColumn {
            Row(verticalAlignment = Alignment.CenterVertically) {
                val chosen = action
                if (chosen != null && actions.size > 1) {
                    IconButton(onClick = { action = null }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = t.back) }
                }
                Column(Modifier.weight(1f).padding(start = if (chosen != null && actions.size > 1) 4.dp else 0.dp)) {
                    Text(label, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                    Text(
                        listOfNotNull(detail, t.inStock(row.quantity, unit)).joinToString(" · "),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            when (val chosen = action) {
                null -> Column {
                    actions.forEach { a -> ActionItem(a, onClick = { action = a }) }
                }
                else -> QuantityStep(row, chosen, unit, onSave, onDone)
            }
        }
    }
}

/** A sheet's content: padded, scrolling when the keyboard or a large font leaves too little room. */
@Composable
private fun SheetColumn(content: @Composable ColumnScope.() -> Unit) {
    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
        content = content,
    )
}

@Composable
private fun ActionItem(action: RowAction, onClick: () -> Unit) {
    val t = LocalTexts.current
    val (icon, title, hint) = when (action) {
        RowAction.Add -> Triple(Icons.Filled.Add, t.add, t.addHint)
        RowAction.Remove -> Triple(AppIcons.Remove, t.remove, t.removeHint)
        RowAction.Recount -> Triple(AppIcons.Recount, t.recount, t.recountHint)
    }
    SheetItem(icon, title, hint, onClick)
}

/** A choice in a sheet: an icon tile, a title and a hint, as the + sheet lists them. */
@Composable
fun SheetItem(icon: ImageVector, title: String, hint: String, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).clickable(onClick = onClick).padding(vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        IconTile(icon)
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            Text(hint, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun QuantityStep(row: Batch, action: RowAction, unit: String, onSave: suspend (StockAction) -> String?, onDone: () -> Unit) {
    val t = LocalTexts.current
    val scope = rememberCoroutineScope()
    var text by remember(action) { mutableStateOf(if (action == RowAction.Recount) row.quantity.toString() else "") }
    var reason by remember { mutableStateOf(RemoveReason.Damaged) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val quantity = parseCount(text)

    Text(
        when (action) {
            RowAction.Add -> t.addHint
            RowAction.Remove -> t.removeHint
            RowAction.Recount -> t.recountHint
        },
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    if (action == RowAction.Remove) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            RemoveReason.entries.forEach { r -> ChoiceChip(t.removeReason(r), reason == r) { reason = r } }
        }
    }
    Stepper(
        label = if (action == RowAction.Recount) t.countedQuantity else t.quantity,
        text = text,
        onText = { text = it; error = null },
        onStep = { delta -> text = ((quantity ?: 0) + delta).coerceAtLeast(0).toString(); error = null },
    )
    val stockAction = quantity?.let { stockActionFor(row, action, it, reason) }
    val problem = stockAction?.let { stockProblem(it, ::isDate) }
    // What the row holds after: the confirmation, read before the one tap.
    if (quantity != null && problem == null) {
        Text(
            t.afterChange(row.quantity, quantityAfter(row, action, quantity), unit),
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.SemiBold,
        )
    }
    problem?.let { ProblemText(t.stockProblem(it)) }
    error?.let { ProblemText(it) }
    Button(
        onClick = {
            val a = stockAction ?: return@Button
            busy = true
            error = null
            scope.launch {
                val failed = onSave(a)
                busy = false
                if (failed == null) onDone() else error = failed.ifBlank { t.saveFailed }
            }
        },
        enabled = stockAction != null && problem == null && !busy && (action == RowAction.Recount || (quantity ?: 0) > 0),
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
    ) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(20.dp), color = MaterialTheme.colorScheme.onPrimary, strokeWidth = 2.dp)
        } else {
            Text(
                when (action) {
                    RowAction.Add -> quantity?.takeIf { it > 0 }?.let { t.addAmount(it, unit) } ?: t.add
                    RowAction.Remove -> quantity?.takeIf { it > 0 }?.let { t.removeAmount(it, unit) } ?: t.remove
                    RowAction.Recount -> t.saveCount
                },
                textAlign = TextAlign.Center,
            )
        }
    }
}

/** A whole-number field between − and + buttons. */
@Composable
private fun Stepper(label: String, text: String, onText: (String) -> Unit, onStep: (Long) -> Unit) {
    val t = LocalTexts.current
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        FilledTonalIconButton(onClick = { onStep(-1) }, modifier = Modifier.size(48.dp)) { Icon(AppIcons.Remove, contentDescription = t.less) }
        OutlinedTextField(
            value = text,
            onValueChange = { v -> onText(v.filter { it.isDigit() }.take(9)) },
            label = { Text(label) },
            singleLine = true,
            textStyle = MaterialTheme.typography.titleLarge.copy(textAlign = TextAlign.Center),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f),
        )
        FilledTonalIconButton(onClick = { onStep(1) }, modifier = Modifier.size(48.dp)) { Icon(Icons.Filled.Add, contentDescription = t.more) }
    }
}

/** Received goods as a new batch: its lot, expiry and quantity, and the warehouse when the shop has more than one. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun NewBatchSheet(
    unit: String,
    warehouses: List<Warehouse>,
    defaultWarehouse: String?,
    onSave: suspend (StockAction) -> String?,
    onDone: () -> Unit,
    onDismiss: () -> Unit,
) {
    val t = LocalTexts.current
    val scope = rememberCoroutineScope()
    var lot by remember { mutableStateOf("") }
    var expiry by remember { mutableStateOf<String?>(null) }
    var text by remember { mutableStateOf("") }
    var warehouseId by remember { mutableStateOf(warehouses.singleOrNull()?.id ?: defaultWarehouse ?: warehouses.firstOrNull()?.id.orEmpty()) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val quantity = parseCount(text)
    val action = StockAction.NewBatch(warehouseId, lot, expiry, quantity ?: 0)
    val problem = stockProblem(action, ::isDate).takeIf { quantity != null }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        SheetColumn {
            Column {
                Text(t.newBatch, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                Text(t.newBatchHint, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (warehouses.size > 1) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    SectionLabel(t.warehouse)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        warehouses.forEach { w -> ChoiceChip(w.name, warehouseId == w.id) { warehouseId = w.id } }
                    }
                }
            }
            OutlinedTextField(
                value = lot,
                onValueChange = { lot = it; error = null },
                label = { Text(t.lotNumber) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            DateField(t.expiryDate, expiry, { expiry = it; error = null }, optional = true)
            Stepper(
                label = t.quantity,
                text = text,
                onText = { text = it; error = null },
                onStep = { delta -> text = ((quantity ?: 0) + delta).coerceAtLeast(0).toString(); error = null },
            )
            problem?.let { ProblemText(t.stockProblem(it)) }
            error?.let { ProblemText(it) }
            Button(
                onClick = {
                    busy = true
                    error = null
                    scope.launch {
                        val failed = onSave(action)
                        busy = false
                        if (failed == null) onDone() else error = failed.ifBlank { t.saveFailed }
                    }
                },
                enabled = quantity != null && quantity > 0 && problem == null && !busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
            ) {
                if (busy) {
                    CircularProgressIndicator(Modifier.size(20.dp), color = MaterialTheme.colorScheme.onPrimary, strokeWidth = 2.dp)
                } else {
                    Text(quantity?.takeIf { it > 0 }?.let { t.addAmount(it, unit) } ?: t.add, textAlign = TextAlign.Center)
                }
            }
        }
    }
}
