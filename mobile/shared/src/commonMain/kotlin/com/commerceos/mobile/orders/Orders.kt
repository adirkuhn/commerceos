package com.commerceos.mobile.orders

import com.commerceos.mobile.api.LineBatch
import com.commerceos.mobile.api.SalesOrder
import com.commerceos.mobile.api.SalesOrderDetail
import io.ktor.http.encodeURLParameter

/** The picking queue's tabs, as the admin's picking page splits them. */
enum class QueueView(val wire: String) { All("all"), Regular("regular"), Frozen("frozen") }

/** What the Orders tab asks GET /picking-queue for. */
data class QueueQuery(val view: QueueView = QueueView.All, val search: String = "", val page: Int = 1, val perPage: Int = PAGE_SIZE) {
    fun path(): String = buildString {
        append("/picking-queue?page=$page&per_page=$perPage")
        if (view != QueueView.All) append("&view=${view.wire}")
        search.trim().takeIf { it.isNotEmpty() }?.let { append("&q=${it.take(MAX_SEARCH).encodeURLParameter()}") }
    }

    companion object {
        const val PAGE_SIZE = 50
        /** The server takes at most 100 characters. */
        const val MAX_SEARCH = 100
    }
}

/** An order's number as people know it: its own, else the channel's. */
fun orderNumber(order: SalesOrder): String = order.number.ifBlank { order.externalOrderId }

/** Who the order is for: the billing name, else the shipping name, else a company. */
fun customerName(order: SalesOrder): String {
    fun name(a: com.commerceos.mobile.api.Address?) = a?.let { "${it.firstName} ${it.lastName}".trim() }.orEmpty()
    return name(order.billing).ifBlank { name(order.shipping) }
        .ifBlank { order.billing?.company.orEmpty() }
        .ifBlank { order.shipping?.company.orEmpty() }
}

/** The order detail as the phone shows it. */
data class OrderView(
    val id: String,
    val number: String,
    val customer: String,
    val shipBy: String?,
    val deliveryDay: String?,
    val deliverySlot: String?,
    val shippingMethod: String,
    val note: String,
    val lines: List<LineView>,
)

/**
 * One line to pick: its SKU code, name and how many; [stockPending] when
 * its stock could not be taken; [batches] the lots it was taken from,
 * soonest expiry first (none for general stock or nothing taken yet).
 */
data class LineView(
    val skuCode: String,
    val name: String,
    val quantity: Long,
    val stockPending: Boolean,
    val linked: Boolean,
    val batches: List<LineBatch> = emptyList(),
)

/**
 * The goods to pick: free lines are billed only (never picked) and a
 * refunded quantity is not picked any more, so neither is listed.
 */
fun orderViewOf(detail: SalesOrderDetail): OrderView {
    val order = detail.order
    val delivery = order.localDelivery?.takeIf { it.date.isNotBlank() }
    return OrderView(
        id = order.id,
        number = orderNumber(order),
        customer = customerName(order),
        shipBy = order.shipByDate?.takeIf { it.isNotBlank() },
        deliveryDay = delivery?.date,
        deliverySlot = delivery?.let { d -> listOf(d.slotStart, d.slotEnd).filter { it.isNotBlank() }.joinToString("–").ifBlank { null } },
        shippingMethod = order.shippingMethodTitle,
        note = order.customerNote.trim(),
        lines = detail.lines.filter { !it.freeLine }.mapNotNull { line ->
            val quantity = line.quantity - line.refundedQuantity
            if (quantity <= 0) null else LineView(line.skuCode, line.name, quantity, line.stockStatus == "pending", line.skuId != null, line.batches)
        },
    )
}
