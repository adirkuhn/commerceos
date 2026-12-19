import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatMonthName } from '../../format/date'

// MonthYearSelect picks a month as two selects, month and year. A
// type="month" input is a plain text box in Safari and Firefox, where any
// text can be typed; two selects can only make a real month.
// value and onChange use 'YYYY-MM', '' for none: until both a month and a
// year are chosen, onChange gets ''. With min ('YYYY-MM'), no earlier
// month is offered: choosing min's year with an earlier month moves the
// month up to min's; a month before min's year still gets ''.
export function MonthYearSelect({ value, onChange, labelledBy, disabled, className, fromYear = 2000, min }: {
  value: string
  onChange: (month: string) => void
  /** The id of the element that names the field. */
  labelledBy: string
  disabled?: boolean
  className?: string
  /** The first year offered; the list runs to next year. */
  fromYear?: number
  /** The earliest month offered, 'YYYY-MM'. */
  min?: string
}) {
  const { t, i18n } = useTranslation('common')
  const [year, setYear] = useState(value.slice(0, 4))
  const [month, setMonth] = useState(value.slice(5, 7))
  useEffect(() => {
    setYear(value.slice(0, 4))
    setMonth(value.slice(5, 7))
  }, [value])

  const months = useMemo(() => Array.from({ length: 12 }, (_, i) =>
    ({ value: String(i + 1).padStart(2, '0'), label: formatMonthName(i + 1, i18n.language) })), [i18n.language])
  const minYear = min ? min.slice(0, 4) : ''
  const minMonth = min ? min.slice(5, 7) : ''
  const years = useMemo(() => {
    const first = Math.max(fromYear, Number(minYear) || 0)
    const last = Math.max(new Date().getFullYear() + 1, first)
    const list = Array.from({ length: last - first + 1 }, (_, i) => String(last - i))
    return year && !list.includes(year) ? [year, ...list] : list
  }, [fromYear, minYear, year])
  const tooEarly = (m: string) => !!minYear && year === minYear && m < minMonth

  const pick = (y: string, m: string) => {
    // min's year with an earlier month (the year just changed): keep the
    // year and move the month up to min's, so the choice is not lost.
    if (y && m && y === minYear && m < minMonth) m = minMonth
    setYear(y)
    setMonth(m)
    const v = y && m ? `${y}-${m}` : ''
    onChange(min && v < min ? '' : v)
  }

  return (
    <div role="group" aria-labelledby={labelledBy} className="flex gap-1">
      <select aria-label={t('monthPicker.month')} value={month} disabled={disabled} onChange={e => pick(year, e.target.value)} className={className}>
        <option value="">{t('monthPicker.month')}</option>
        {months.map(m => <option key={m.value} value={m.value} disabled={tooEarly(m.value)}>{m.label}</option>)}
      </select>
      <select aria-label={t('monthPicker.year')} value={year} disabled={disabled} onChange={e => pick(e.target.value, month)} className={className}>
        <option value="">{t('monthPicker.year')}</option>
        {years.map(y => <option key={y} value={y}>{y}</option>)}
      </select>
    </div>
  )
}
