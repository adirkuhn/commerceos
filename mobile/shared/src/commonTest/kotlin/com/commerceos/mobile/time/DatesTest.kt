package com.commerceos.mobile.time

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class DatesTest {
    @Test
    fun daysAtAnOffset() {
        // 2026-12-20T23:30:00Z
        assertEquals("2026-12-20", isoDate(utcMillis("2026-12-20")!! + 23 * 3_600_000L + 30 * 60_000L, 0))
        assertEquals("2026-12-21", isoDate(utcMillis("2026-12-20")!! + 23 * 3_600_000L + 30 * 60_000L, 3600))
        assertEquals("2026-12-19", isoDate(utcMillis("2026-12-20")!! + 30 * 60_000L, -3600))
        assertEquals("1970-01-01", isoDateUtc(0))
        assertEquals("2028-02-29", isoDateUtc(utcMillis("2028-02-29")!!))
    }

    @Test
    fun realDatesOnly() {
        assertTrue(isDate("2028-02-29"))
        assertFalse(isDate("2027-02-29"))
        assertFalse(isDate("2027-13-01"))
        assertFalse(isDate("27-01-01"))
    }

    @Test
    fun theEdgesOfADayInATimeZone() {
        assertEquals("2026-12-21T00:00:00+01:00", startOfDay("2026-12-21", 3600))
        assertEquals("2026-12-21T23:59:59-03:00", endOfDay("2026-12-21", -10800))
        assertEquals("2026-12-21T00:00:00+05:30", startOfDay("2026-12-21", 19800))
        assertEquals("2026-12-21T00:00:00+00:00", startOfDay("2026-12-21", 0))
    }
}
