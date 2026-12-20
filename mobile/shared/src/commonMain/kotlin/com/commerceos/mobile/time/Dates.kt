package com.commerceos.mobile.time

import com.commerceos.mobile.platform.utcOffsetSeconds
import kotlin.time.Clock

/** The calendar day (YYYY-MM-DD) of [epochMillis] at a UTC offset of [offsetSeconds]. */
fun isoDate(epochMillis: Long, offsetSeconds: Int): String {
    val days = (epochMillis + offsetSeconds * 1000L).floorDiv(86_400_000L)
    return civil(days)
}

/** The UTC calendar day of a date picker's selection (it picks midnight UTC). */
fun isoDateUtc(epochMillis: Long): String = isoDate(epochMillis, 0)

/** Midnight UTC of a YYYY-MM-DD day, in milliseconds: what a date picker starts on. */
fun utcMillis(date: String): Long? {
    val (y, m, d) = parseDate(date) ?: return null
    return daysFromCivil(y, m, d) * 86_400_000L
}

/** Whether [text] is a real YYYY-MM-DD day. */
fun isDate(text: String): Boolean = parseDate(text)?.let { (y, m, d) -> civil(daysFromCivil(y, m, d)) == text } ?: false

/** The start of a day at a UTC offset, as an RFC 3339 time: 2026-12-21T00:00:00+01:00. */
fun startOfDay(date: String, offsetSeconds: Int): String = "${date}T00:00:00${offset(offsetSeconds)}"

/** The last second of a day at a UTC offset. */
fun endOfDay(date: String, offsetSeconds: Int): String = "${date}T23:59:59${offset(offsetSeconds)}"

/** Today on this phone. */
fun today(): String {
    val now = Clock.System.now().toEpochMilliseconds()
    return isoDate(now, utcOffsetSeconds(now))
}

/** This phone's UTC offset on [date]. */
fun offsetOn(date: String): Int = utcMillis(date)?.let(::utcOffsetSeconds) ?: 0

private fun offset(seconds: Int): String {
    val sign = if (seconds < 0) "-" else "+"
    val abs = kotlin.math.abs(seconds) / 60
    return "$sign${(abs / 60).toString().padStart(2, '0')}:${(abs % 60).toString().padStart(2, '0')}"
}

private fun parseDate(text: String): Triple<Int, Int, Int>? {
    if (!Regex("""\d{4}-\d{2}-\d{2}""").matches(text)) return null
    val parts = text.split('-').map { it.toInt() }
    return Triple(parts[0], parts[1], parts[2])
}

// Howard Hinnant's days_from_civil / civil_from_days.
private fun daysFromCivil(year: Int, month: Int, day: Int): Long {
    val y = (if (month <= 2) year - 1 else year).toLong()
    val era = y.floorDiv(400L)
    val yoe = y - era * 400
    val mp = (month + 9) % 12
    val doy = (153 * mp + 2) / 5 + day - 1
    val doe = yoe * 365 + yoe / 4 - yoe / 100 + doy
    return era * 146_097 + doe - 719_468
}

private fun civil(days: Long): String {
    val z = days + 719_468
    val era = z.floorDiv(146_097L)
    val doe = z - era * 146_097
    val yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365
    val doy = doe - (365 * yoe + yoe / 4 - yoe / 100)
    val mp = (5 * doy + 2) / 153
    val d = doy - (153 * mp + 2) / 5 + 1
    val m = if (mp < 10) mp + 3 else mp - 9
    val y = yoe + era * 400 + if (m <= 2) 1 else 0
    return "${y.toString().padStart(4, '0')}-${m.toString().padStart(2, '0')}-${d.toString().padStart(2, '0')}"
}
