package com.commerceos.mobile.home

import com.commerceos.mobile.api.TodayQueue

/** How urgent a problem is: danger first, as the admin's Today page shows it. */
enum class Tone { Danger, Warning }

/** A problem the shop has right now, from /dashboard/today. */
enum class Attention(val tone: Tone) {
    ExpiredBatches(Tone.Danger),
    StockIssues(Tone.Danger),
    ExpiringBatches(Tone.Warning),
    UnmatchedSkus(Tone.Warning),
}

data class AttentionItem(val kind: Attention, val count: Long)

/**
 * The "Needs attention" list, built as the admin's TodayPage builds it
 * (frontend/src/dashboard/TodayPage.tsx, attentionItems): only problems that
 * exist now, in the same order. Empty means nothing needs attention.
 */
fun attentionItems(queue: TodayQueue): List<AttentionItem> = buildList {
    if (queue.expiredBatches > 0) add(AttentionItem(Attention.ExpiredBatches, queue.expiredBatches))
    if (queue.stockIssues > 0) add(AttentionItem(Attention.StockIssues, queue.stockIssues))
    if (queue.expiringBatches > 0) add(AttentionItem(Attention.ExpiringBatches, queue.expiringBatches))
    if (queue.unmatchedSkus > 0) add(AttentionItem(Attention.UnmatchedSkus, queue.unmatchedSkus))
}

/** The tab that shows a problem, when the phone has one: tapping it there opens that tab. */
fun attentionTab(kind: Attention): AppTab? = when (kind) {
    Attention.ExpiredBatches, Attention.ExpiringBatches -> AppTab.Expiring
    Attention.StockIssues -> AppTab.Orders
    Attention.UnmatchedSkus -> null
}
