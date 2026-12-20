package com.commerceos.mobile.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.commerceos.mobile.api.Batch
import com.commerceos.mobile.api.Warehouse
import com.commerceos.mobile.home.Abilities
import com.commerceos.mobile.products.DiscountType
import com.commerceos.mobile.products.PromotionForm
import com.commerceos.mobile.products.SkuFields
import com.commerceos.mobile.products.StockAction
import com.commerceos.mobile.products.StockView
import com.commerceos.mobile.products.parseCount
import com.commerceos.mobile.products.parseMoney
import com.commerceos.mobile.products.parsePercent
import com.commerceos.mobile.products.priceProblem
import com.commerceos.mobile.products.promotionProblem
import com.commerceos.mobile.products.stockProblem
import com.commerceos.mobile.time.isDate
import com.commerceos.mobile.time.isoDateUtc
import com.commerceos.mobile.time.today
import com.commerceos.mobile.time.utcMillis
import kotlinx.coroutines.launch

/** What a form's Save found: a problem to fix, or the summary to confirm. */
private sealed interface Checked {
    data class Problem(val text: String) : Checked
    data class Confirm(val summary: String, val save: suspend () -> String?) : Checked
}

/**
 * A form in a dialog: Save checks it, then asks to confirm with a summary,
 * then saves. A refusal shows the server's own text and keeps the form.
 */
@Composable
private fun FormDialog(title: String, onDismiss: () -> Unit, onDone: () -> Unit, check: () -> Checked, content: @Composable ColumnScope.() -> Unit) {
    val t = LocalTexts.current
    val scope = rememberCoroutineScope()
    var problem by remember { mutableStateOf<String?>(null) }
    var confirming by remember { mutableStateOf<Checked.Confirm?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val confirm = confirming
    if (confirm != null) {
        AlertDialog(
            onDismissRequest = { if (!busy) confirming = null },
            title = { Text(t.confirmTitle) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(confirm.summary)
                    error?.let { ProblemText(it) }
                }
            },
            confirmButton = {
                TextButton(
                    enabled = !busy,
                    onClick = {
                        busy = true
                        error = null
                        scope.launch {
                            val failed = confirm.save()
                            busy = false
                            if (failed == null) onDone() else error = failed.ifBlank { t.saveFailed }
                        }
                    },
                ) { Text(t.save) }
            },
            dismissButton = { TextButton(enabled = !busy, onClick = { confirming = null; error = null }) { Text(t.cancel) } },
        )
        return
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                content()
                problem?.let { ProblemText(it) }
            }
        },
        confirmButton = {
            TextButton(onClick = {
                when (val c = check()) {
                    is Checked.Problem -> problem = c.text
                    is Checked.Confirm -> {
                        problem = null
                        confirming = c
                    }
                }
            }) { Text(t.save) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(t.cancel) } },
    )
}

/** An amount as it is typed in this language: 4.99 or 4,99. */
@Composable
private fun amountText(minor: Long?): String {
    if (minor == null) return ""
    val comma = LocalTexts.current.money(100, "EUR").contains(',')
    return "${minor / 100}${if (comma) ',' else '.'}${(minor % 100).toString().padStart(2, '0')}"
}

@Composable
private fun NumberField(label: String, value: String, onChange: (String) -> Unit, decimal: Boolean) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        label = { Text(label) },
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = if (decimal) KeyboardType.Decimal else KeyboardType.Number),
        modifier = Modifier.fillMaxWidth(),
    )
}

/** A day picked from the calendar; [optional] adds a way to clear it. */
@Composable
private fun DateField(label: String, value: String?, onChange: (String?) -> Unit, optional: Boolean) {
    val t = LocalTexts.current
    var picking by remember { mutableStateOf(false) }
    Column {
        Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = { picking = true }) { Text(value ?: t.pickDate) }
            if (optional && value != null) TextButton(onClick = { onChange(null) }) { Text(t.clearDate) }
        }
    }
    if (picking) {
        val state = rememberDatePickerState(initialSelectedDateMillis = value?.let(::utcMillis))
        DatePickerDialog(
            onDismissRequest = { picking = false },
            confirmButton = {
                TextButton(onClick = {
                    state.selectedDateMillis?.let { onChange(isoDateUtc(it)) }
                    picking = false
                }) { Text("OK") }
            },
            dismissButton = { TextButton(onClick = { picking = false }) { Text(t.cancel) } },
        ) { DatePicker(state) }
    }
}

@Composable
fun PriceDialog(sku: SkuFields, onSave: suspend (Long, Long?, String?) -> String?, onDone: () -> Unit, onDismiss: () -> Unit) {
    val t = LocalTexts.current
    val initialPrice = amountText(sku.price)
    val initialSale = amountText(sku.salePrice)
    var price by remember { mutableStateOf(initialPrice) }
    var sale by remember { mutableStateOf(initialSale) }
    var saleEnd by remember { mutableStateOf(sku.saleEnd) }
    FormDialog(t.changePrice, onDismiss, onDone, check = {
        val p = parseMoney(price)
        val s = sale.takeIf { it.isNotBlank() }?.let { parseMoney(it) ?: -1L }
        val problem = when {
            s == -1L -> com.commerceos.mobile.products.PriceProblem.Missing
            else -> priceProblem(p, s, saleEnd)
        }
        if (problem != null) {
            Checked.Problem(t.priceProblem(problem))
        } else {
            val newPrice = p!!
            val end = saleEnd.takeIf { s != null }
            Checked.Confirm(t.confirmPrice(t.money(newPrice, sku.currency), s?.let { t.money(it, sku.currency) })) { onSave(newPrice, s, end) }
        }
    }) {
        NumberField(t.price, price, { price = it }, decimal = true)
        NumberField(t.salePrice, sale, { sale = it }, decimal = true)
        DateField(t.saleEnds, saleEnd, { saleEnd = it }, optional = true)
    }
}

private enum class StockMode { Recount, Add, New }

@Composable
fun StockDialog(
    sku: SkuFields,
    stock: StockView,
    warehouses: List<Warehouse>,
    abilities: Abilities,
    onSave: suspend (StockAction) -> String?,
    onDone: () -> Unit,
    onDismiss: () -> Unit,
) {
    val t = LocalTexts.current
    val unit = t.unit(sku.unitType)
    val modes = buildList {
        if (abilities.recount) add(StockMode.Recount)
        if (abilities.receive && stock.batches.isNotEmpty()) add(StockMode.Add)
        if (abilities.receive) add(StockMode.New)
    }
    var mode by remember { mutableStateOf(modes.first()) }
    // What to count or add to: a general stock row or a batch.
    val targets: List<Batch> = when (mode) {
        StockMode.Recount -> stock.general + stock.batches
        StockMode.Add -> stock.batches
        StockMode.New -> emptyList()
    }
    var target by remember(mode) { mutableStateOf(targets.firstOrNull()) }
    var quantity by remember(mode) { mutableStateOf("") }
    var lot by remember { mutableStateOf("") }
    var expiry by remember { mutableStateOf<String?>(null) }
    var warehouseId by remember { mutableStateOf(warehouses.singleOrNull()?.id ?: stock.general.firstOrNull()?.warehouseId.orEmpty()) }
    val names = warehouses.associate { it.id to it.name }
    fun label(row: Batch) = (if (row.general) t.generalStock else t.lot(row.lotNumber) + (row.expiryDate?.let { " · " + t.expires(it) } ?: "")) +
        (if (warehouses.size > 1) " · ${names[row.warehouseId].orEmpty()}" else "") + " (${row.quantity}$unit)"

    FormDialog(t.changeStock, onDismiss, onDone, check = {
        val count = parseCount(quantity)
        val row = target
        val action: StockAction? = when (mode) {
            StockMode.Recount -> row?.let { StockAction.Recount(it.warehouseId, it.id.takeIf { _ -> !it.general }, count ?: -1L) }
            StockMode.Add -> row?.let { StockAction.AddToBatch(it.warehouseId, it.id, count ?: 0L) }
            StockMode.New -> StockAction.NewBatch(warehouseId, lot, expiry, count ?: 0L)
        }
        val problem = if (action == null) com.commerceos.mobile.products.StockProblem.NoWarehouse else stockProblem(action, ::isDate)
        if (problem != null || action == null) {
            Checked.Problem(t.stockProblem(problem!!))
        } else {
            val summary = when (action) {
                is StockAction.Recount -> t.confirmRecount(label(row!!), action.counted, unit)
                is StockAction.AddToBatch -> t.confirmAdd(label(row!!), action.quantity, unit)
                is StockAction.NewBatch -> t.confirmNewBatch(action.lot, action.expiry, action.quantity, unit)
            }
            Checked.Confirm(summary) { onSave(action) }
        }
    }) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            modes.forEach { m ->
                FilterChip(
                    selected = mode == m,
                    onClick = { mode = m },
                    label = {
                        Text(
                            when (m) {
                                StockMode.Recount -> t.recount
                                StockMode.Add -> t.addStock
                                StockMode.New -> t.newBatch
                            },
                        )
                    },
                )
            }
        }
        if (mode == StockMode.Recount) Text(t.recountHint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (mode != StockMode.New) {
            Text(t.whatToCount, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            targets.forEach { row ->
                Row(
                    Modifier.fillMaxWidth().clickable { target = row },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(selected = target == row, onClick = { target = row })
                    Text(label(row), style = MaterialTheme.typography.bodyMedium)
                }
            }
        } else {
            if (warehouses.size > 1) {
                Text(t.warehouse, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                warehouses.forEach { w ->
                    Row(Modifier.fillMaxWidth().clickable { warehouseId = w.id }, verticalAlignment = Alignment.CenterVertically) {
                        RadioButton(selected = warehouseId == w.id, onClick = { warehouseId = w.id })
                        Text(w.name)
                    }
                }
            }
            OutlinedTextField(value = lot, onValueChange = { lot = it }, label = { Text(t.lotNumber) }, singleLine = true, modifier = Modifier.fillMaxWidth())
            DateField(t.expiryDate, expiry, { expiry = it }, optional = true)
        }
        NumberField(if (mode == StockMode.Recount) t.countedQuantity else t.quantity, quantity, { quantity = it }, decimal = false)
    }
}

@Composable
fun PromotionDialog(productName: String, currency: String, onSave: suspend (PromotionForm) -> String?, onDone: () -> Unit, onDismiss: () -> Unit) {
    val t = LocalTexts.current
    var name by remember { mutableStateOf(productName) }
    var type by remember { mutableStateOf(DiscountType.Percentage) }
    var value by remember { mutableStateOf("") }
    var startsOn by remember { mutableStateOf(today()) }
    var endsOn by remember { mutableStateOf<String?>(null) }
    var active by remember { mutableStateOf(true) }
    FormDialog(t.createPromotion, onDismiss, onDone, check = {
        val amount = if (type == DiscountType.Percentage) parsePercent(value) else parseMoney(value)
        val form = PromotionForm(name, type, amount ?: 0L, startsOn, endsOn, active)
        val problem = promotionProblem(form, ::isDate)
        if (problem != null) {
            Checked.Problem(t.promotionProblem(problem))
        } else {
            val shown = if (type == DiscountType.Percentage) "${value.trim().removeSuffix("%").trim()} %" else t.money(form.value, currency)
            Checked.Confirm(t.confirmPromotion(form.name.trim(), "${t.discountType(type)} $shown", startsOn, endsOn)) { onSave(form) }
        }
    }) {
        OutlinedTextField(value = name, onValueChange = { name = it }, label = { Text(t.promotionName) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            DiscountType.entries.forEach { d ->
                Row(Modifier.fillMaxWidth().clickable { type = d }, verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = type == d, onClick = { type = d })
                    Text(t.discountType(d))
                }
            }
        }
        NumberField(t.discountValue(type), value, { value = it }, decimal = true)
        DateField(t.startsOn, startsOn, { it?.let { d -> startsOn = d } }, optional = false)
        DateField(t.endsOn, endsOn, { endsOn = it }, optional = true)
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp)) {
            Column(Modifier.weight(1f)) {
                Text(t.activeNow)
                Text(t.activeNowHint, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Switch(checked = active, onCheckedChange = { active = it })
        }
    }
}
