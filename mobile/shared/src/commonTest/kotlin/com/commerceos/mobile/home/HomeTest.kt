package com.commerceos.mobile.home

import com.commerceos.mobile.api.ModuleState
import com.commerceos.mobile.api.TodayQueue
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class HomeTest {
    @Test
    fun nothingNeedsAttentionOnAQuietDay() {
        assertEquals(emptyList(), attentionItems(TodayQueue(toPick = 4, toPack = 9, shipToday = 3)))
    }

    @Test
    fun aProblemOpensTheTabThatShowsIt() {
        assertEquals(AppTab.Expiring, attentionTab(Attention.ExpiredBatches))
        assertEquals(AppTab.Expiring, attentionTab(Attention.ExpiringBatches))
        assertEquals(AppTab.Orders, attentionTab(Attention.StockIssues))
        assertNull(attentionTab(Attention.UnmatchedSkus), "linking SKUs is done in the admin")
    }

    @Test
    fun problemsComeInTheAdminsOrderDangerFirst() {
        val items = attentionItems(TodayQueue(stockIssues = 2, unmatchedSkus = 1, expiringBatches = 5, expiredBatches = 3))
        assertEquals(
            listOf(
                AttentionItem(Attention.ExpiredBatches, 3),
                AttentionItem(Attention.StockIssues, 2),
                AttentionItem(Attention.ExpiringBatches, 5),
                AttentionItem(Attention.UnmatchedSkus, 1),
            ),
            items,
        )
        assertEquals(listOf(Tone.Danger, Tone.Danger, Tone.Warning, Tone.Warning), items.map { it.kind.tone })
    }

    @Test
    fun onlyProblemsThatExistAreListed() {
        assertEquals(listOf(AttentionItem(Attention.UnmatchedSkus, 7)), attentionItems(TodayQueue(unmatchedSkus = 7)))
    }

    private val financialOn = listOf(ModuleState("warehouse", true), ModuleState("financial", true))
    private val financialOff = listOf(ModuleState("financial", false))

    @Test
    fun incomingNeedsTheFinancialModule() {
        assertTrue(canUseIncoming("customer_owner", null, financialOn))
        assertFalse(canUseIncoming("customer_owner", null, financialOff))
        assertFalse(canUseIncoming("customer_owner", null, null))
    }

    @Test
    fun aReadOnlyUserNeedsTheUploadRule() {
        assertFalse(canUseIncoming("customer_user", emptyList(), financialOn))
        assertFalse(canUseIncoming("customer_user", null, financialOn))
        assertTrue(canUseIncoming("customer_user", listOf("finance.incoming_documents.create"), financialOn))
        assertTrue(canUseIncoming("customer_admin", emptyList(), financialOn))
        assertFalse(canUseIncoming(null, null, financialOn))
    }

    @Test
    fun theRoleIsReadFromTheAccessToken() {
        val token = "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VyX2lkIjogInUxIiwgInRlbmFudF9pZCI6ICJ0MSIsICJyb2xlIjogImN1c3RvbWVyX3VzZXIifQ.sig"
        assertEquals("customer_user", roleOf(token))
        assertNull(roleOf("not-a-token"))
        assertNull(roleOf("a.%%%.c"))
    }

    @Test
    fun versionsCompareByNumber() {
        assertTrue(isAtLeast("0.1.0", ""))
        assertTrue(isAtLeast("0.1.0", "0.1.0"))
        assertTrue(isAtLeast("0.10.0", "0.9.5"))
        assertFalse(isAtLeast("0.1.0", "0.2"))
        assertFalse(isAtLeast("1.0", "1.0.1"))
    }
}
