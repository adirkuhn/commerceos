package com.commerceos.mobile.i18n

import com.commerceos.mobile.home.Attention
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertSame

class TextsTest {
    @Test
    fun followsThePhonesLanguage() {
        assertSame(Nl, textsFor("nl-NL"))
        assertSame(Nl, textsFor("nl_BE"))
        assertSame(PtBr, textsFor("pt-BR"))
        assertSame(En, textsFor("en-GB"))
        assertSame(En, textsFor("de-DE"))
        assertSame(En, textsFor(""))
    }

    @Test
    fun countsTakeTheRightForm() {
        assertEquals("1 order waiting on stock", En.attention(Attention.StockIssues, 1))
        assertEquals("2 orders waiting on stock", En.attention(Attention.StockIssues, 2))
        assertEquals("2 bestellingen wachten op voorraad", Nl.attention(Attention.StockIssues, 2))
        assertEquals("0 lote vencido para baixar", PtBr.attention(Attention.ExpiredBatches, 0))
        assertEquals("pedidos para embalar", PtBr.toPack(5))
    }
}
