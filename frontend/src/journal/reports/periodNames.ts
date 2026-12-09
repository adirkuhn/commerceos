import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { formatMonthName, formatMonthYear } from '../../format/date'
import { firstDay, isQuarter, isYear, monthNumber, yearOfMonth, type MonthRange } from './reportFilter'

const quarterOf = (m: number) => Math.floor((monthNumber(m) - 1) / 3) + 1

// useRangeName names periods in the screen's language: range for the
// filter's words ("November 2026", "quarter 4 2026", "2026", "Nov 2025 –
// Feb 2026"), column for a column's head ("Nov 2026", "Q4 2026", "2026").
export function useRangeName() {
  const { t, i18n } = useTranslation('journal')
  return useMemo(() => {
    const short = (m: number) => formatMonthYear(firstDay(m))
    const range = (r: MonthRange): string => {
      if (r.from === r.to) return `${formatMonthName(monthNumber(r.from), i18n.language)} ${yearOfMonth(r.from)}`
      if (isQuarter(r)) return t('reports.filter.quarterName', { n: quarterOf(r.from), year: yearOfMonth(r.from) })
      if (isYear(r)) return String(yearOfMonth(r.from))
      return `${short(r.from)} – ${short(r.to)}`
    }
    const column = (r: MonthRange): string => {
      if (r.from === r.to) return short(r.from)
      if (isQuarter(r)) return t('reports.filter.quarterColumn', { n: quarterOf(r.from), year: yearOfMonth(r.from) })
      if (isYear(r)) return String(yearOfMonth(r.from))
      return `${short(r.from)} – ${short(r.to)}`
    }
    return { range, column }
  }, [t, i18n.language])
}
