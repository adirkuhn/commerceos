import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatMonthName } from '../../format/date'

// MonthYearSelect picks a month as two selects, month and year. A
// type="month" input is a plain text box in Safari and Firefox, where any
// text can be typed; two selects can only make a real month.
// value and onChange use 'YYYY-MM', '' for none: until both a month and a
// year are chosen, onChange gets ''.
export function MonthYearSelect({ value, onChange, labelledBy, disabled, className, fromYear = 2000 }: {
  value: string
  onChange: (month: string) => void
  /** The id of the element that names the field. */
  labelledBy: string
  disabled?: boolean
  className?: string
  /** The first year offered; the list runs to next year. */
  fromYear?: number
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
  const years = useMemo(() => {
    const last = new Date().getFullYear() + 1
    const list = Array.from({ length: last - fromYear + 1 }, (_, i) => String(last - i))
    return year && !list.includes(year) ? [year, ...list] : list
  }, [fromYear, year])

  const pick = (y: string, m: string) => {
    setYear(y)
    setMonth(m)
    onChange(y && m ? `${y}-${m}` : '')
  }

  return (
    <div role="group" aria-labelledby={labelledBy} className="flex gap-1">
      <select aria-label={t('monthPicker.month')} value={month} disabled={disabled} onChange={e => pick(year, e.target.value)} className={className}>
        <option value="">{t('monthPicker.month')}</option>
        {months.map(m => <option key={m.value} value={m.value}>{m.label}</option>)}
      </select>
      <select aria-label={t('monthPicker.year')} value={year} disabled={disabled} onChange={e => pick(e.target.value, month)} className={className}>
        <option value="">{t('monthPicker.year')}</option>
        {years.map(y => <option key={y} value={y}>{y}</option>)}
      </select>
    </div>
  )
}
